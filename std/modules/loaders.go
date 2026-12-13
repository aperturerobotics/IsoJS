package modules

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Labels that finish each loader's scope digest, so loaders of different shapes never collide.
const (
	memoryScopeLabel = "memory-loader:v1"
	fsScopeLabel     = "fs-loader:v1"
)

// maxLinkHops bounds how many symbolic links a confined path may follow before it is refused.
const maxLinkHops = 40

// Prefixes of bare specifiers that always name built-in namespaces rather than files.
const (
	stdSpecifierPrefix  = "std:"
	nodeSpecifierPrefix = "node:"
	fileURLPrefix       = "file:"
)

// moduleExtensions are the extensions appended, in order, to a specifier written without one.
var moduleExtensions = []string{".js", ".mjs", ".ts"}

// indexFiles are the directory entry points tried, in order, after the extensions.
var indexFiles = []string{"/index.js", "/index.ts"}

// knownExtensions are the extensions a specifier may already end in, so no other is appended.
var knownExtensions = map[string]bool{".js": true, ".mjs": true, ".ts": true, ".mts": true, ".json": true}

// ---------------------------------------------------------------------------
// MemoryLoader
// ---------------------------------------------------------------------------

// memoryEntryKind classifies what a MemoryLoader stores under a key.
type memoryEntryKind uint8

const (
	memorySource memoryEntryKind = iota
	memoryCompiled
	memoryValue
)

// memoryEntry is one module held by a MemoryLoader.
//
// A source entry also remembers what it last compiled to as each kind of module. Those compilations are cleared
// whenever new modules arrive, and are only accepted after Load handed out this exact source for that kind, so a
// stale notification from an earlier compilation can never overwrite newer text.
type memoryEntry struct {
	kind memoryEntryKind
	// id is the name the module was inserted under, reported back to the graph as its identity.
	id string

	// Source modules.
	code                string
	typescript          bool
	compiled            *CachedCompiled
	compiledAllowed     bool
	compiledJSON        *CompiledModule
	compiledJSONAllowed bool

	// Precompiled modules.
	module CompiledModule
	hasTLA bool

	// Host values.
	value HostValue
}

// clearCompilations forgets every cached compilation of a source entry.
func (e *memoryEntry) clearCompilations() {
	e.compiled = nil
	e.compiledAllowed = false
	e.compiledJSON = nil
	e.compiledJSONAllowed = false
}

// MemoryLoader is an in-memory module loader holding source text, precompiled modules and host values.
//
// Keys are normalized (forward slashes, no leading "./"), relative specifiers resolve lexically against the
// importing module, and a specifier without an extension also tries the usual module extensions and index
// files. A bare specifier it does not hold falls through to the host's own modules. It is safe for concurrent
// use.
type MemoryLoader struct {
	mu          sync.RWMutex
	entries     map[string]*memoryEntry
	cacheHits   atomic.Uint64
	cacheMisses atomic.Uint64
}

// NewMemoryLoader creates an empty in-memory module loader.
func NewMemoryLoader() *MemoryLoader {
	return &MemoryLoader{entries: make(map[string]*memoryEntry)}
}

// WithSource adds a JavaScript module and returns the loader for chaining.
func (m *MemoryLoader) WithSource(id, code string) *MemoryLoader {
	return m.InsertSource(id, code)
}

// WithTS adds a TypeScript module, whose types are erased before it runs, and returns the loader for chaining.
func (m *MemoryLoader) WithTS(id, code string) *MemoryLoader {
	return m.InsertTS(id, code)
}

// WithCompiled adds a module the embedder compiled, and whether it awaits at its top level.
func (m *MemoryLoader) WithCompiled(id string, mod CompiledModule, hasTLA bool) *MemoryLoader {
	return m.InsertCompiled(id, mod, hasTLA)
}

// WithValue adds a value a run imports as it is, such as a host namespace.
func (m *MemoryLoader) WithValue(id string, val HostValue) *MemoryLoader {
	return m.InsertValue(id, val)
}

// InsertSource stores a JavaScript module under the normalized id and invalidates cached compilations.
func (m *MemoryLoader) InsertSource(id, code string) *MemoryLoader {
	m.insert(&memoryEntry{kind: memorySource, id: id, code: code})
	return m
}

// InsertTS stores a TypeScript module under the normalized id and invalidates cached compilations.
func (m *MemoryLoader) InsertTS(id, code string) *MemoryLoader {
	m.insert(&memoryEntry{kind: memorySource, id: id, code: code, typescript: true})
	return m
}

// InsertCompiled stores a precompiled module under the normalized id.
func (m *MemoryLoader) InsertCompiled(id string, mod CompiledModule, hasTLA bool) *MemoryLoader {
	m.insert(&memoryEntry{kind: memoryCompiled, id: id, module: mod, hasTLA: hasTLA})
	return m
}

// InsertValue stores a host value module under the normalized id.
func (m *MemoryLoader) InsertValue(id string, val HostValue) *MemoryLoader {
	m.insert(&memoryEntry{kind: memoryValue, id: id, value: val})
	return m
}

// insert stores one entry after dropping every cached compilation: a module's lowered form depends on whether
// its imports await, so keeping any compilation past an insertion could serve a graph that changed.
func (m *MemoryLoader) insert(entry *memoryEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, stored := range m.entries {
		stored.clearCompilations()
	}
	m.entries[normalizeKey(entry.id)] = entry
}

// CacheHits returns how many imports were answered by a cached compilation.
func (m *MemoryLoader) CacheHits() uint64 {
	return m.cacheHits.Load()
}

// CacheMisses returns how many imports handed out source that still had to be compiled.
func (m *MemoryLoader) CacheMisses() uint64 {
	return m.cacheMisses.Load()
}

// ClearCache forgets every cached compilation, so the next import of each source module compiles it again.
func (m *MemoryLoader) ClearCache() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, stored := range m.entries {
		stored.clearCompilations()
	}
}

// Scope returns a digest of every module the loader holds, identifying what it would answer.
func (m *MemoryLoader) Scope() string {
	// Hold the read lock while hashing the entries.
	m.mu.RLock()
	defer m.mu.RUnlock()

	// Hash entries in key order so the digest is deterministic.
	keys := make([]string, 0, len(m.entries))
	for key := range m.entries {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	// Hash the entry count and then each entry's key and the fields that decide
	// what it answers, with a marker for each kind.
	digest := newScopeDigest(memoryScopeLabel)
	digest.count(len(keys))
	for _, key := range keys {
		entry := m.entries[key]
		digest.text(key)
		switch entry.kind {
		case memorySource:
			digest.text("source")
			digest.flag(entry.typescript)
			digest.text(entry.code)
		case memoryCompiled:
			digest.text("module")
			digest.flag(entry.hasTLA)
			digest.text(entry.module.Name)
			digest.flag(entry.module.TypeScript)
			digest.text(entry.module.Code)
		case memoryValue:
			digest.text("value")
		}
	}
	return digest.finish()
}

// ScopeID returns the loader's scope digest; a memory loader always has one.
func (m *MemoryLoader) ScopeID() (string, bool) {
	return m.Scope(), true
}

// Load resolves and loads specifier as a JavaScript import.
func (m *MemoryLoader) Load(referrer *string, specifier string) (*LoadedModule, error) {
	return m.loadForKind(referrer, specifier, ImportKindJS, nil)
}

// LoadWithContext resolves and loads specifier for the import kind ctx carries, caching JSON separately.
func (m *MemoryLoader) LoadWithContext(referrer *string, specifier string, ctx *LoadContext) (*LoadedModule, error) {
	kind := ImportKindJS
	if ctx != nil {
		ctx.MarkKindAware()
		kind = ctx.Kind()
	}
	return m.loadForKind(referrer, specifier, kind, ctx)
}

// loadForKind resolves a specifier to a stored key and hands out the entry as the requested import kind.
func (m *MemoryLoader) loadForKind(referrer *string, specifier string, kind ImportKind, ctx *LoadContext) (*LoadedModule, error) {
	// Relative specifiers resolve lexically against the referrer; everything else is looked up as written.
	relative := isRelativeSpecifier(specifier)
	base := normalizeKey(specifier)
	if relative {
		resolved, err := resolveRelativeKey(referrer, specifier)
		if err != nil {
			return nil, err
		}
		base = resolved
	}

	// Hold the write lock, then try each candidate key for the base, and fail only
	// for a relative specifier that matched nothing.
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, candidate := range keyCandidates(base) {
		if entry, ok := m.entries[candidate]; ok {
			return m.handOut(entry, kind, ctx), nil
		}
	}
	if relative {
		return nil, fmt.Errorf("Module not found: %q", specifier)
	}
	return nil, nil
}

// handOut converts a stored entry into the module a run receives for the requested import kind. The caller
// holds the write lock, since handing out source permits its later compilation to be cached.
func (m *MemoryLoader) handOut(entry *memoryEntry, kind ImportKind, ctx *LoadContext) *LoadedModule {
	switch entry.kind {
	case memoryCompiled:
		return &LoadedModule{Kind: LoadedCompiled, ID: entry.id, Module: entry.module, HasTLA: entry.hasTLA}
	case memoryValue:
		return &LoadedModule{Kind: LoadedValue, ID: entry.id, Value: entry.value}
	}

	// Source entries answer from the cache of the requested kind when they can.
	if kind == ImportKindJSON {
		if entry.compiledJSON != nil {
			m.cacheHits.Add(1)
			if ctx != nil {
				ctx.MarkCachedJSON()
			}
			return &LoadedModule{Kind: LoadedCompiled, ID: entry.id, Module: *entry.compiledJSON}
		}
		entry.compiledJSONAllowed = true
	} else {
		if entry.compiled != nil {
			m.cacheHits.Add(1)
			return &LoadedModule{Kind: LoadedCompiled, ID: entry.id, Module: entry.compiled.Module, HasTLA: entry.compiled.HasTLA}
		}
		entry.compiledAllowed = true
	}
	m.cacheMisses.Add(1)
	return &LoadedModule{Kind: LoadedSource, ID: entry.id, Code: entry.code, TypeScript: entry.typescript}
}

// OnCompiled caches a JavaScript compilation of the source module id.
func (m *MemoryLoader) OnCompiled(id string, mod CompiledModule, hasTLA bool) {
	m.OnCompiledWithKind(ImportKindJS, id, mod, hasTLA)
}

// OnCompiledWithKind caches a compilation of the source module id for the given import kind, provided the
// loader handed out its current source for that kind.
func (m *MemoryLoader) OnCompiledWithKind(kind ImportKind, id string, mod CompiledModule, hasTLA bool) {
	// Hold the write lock and keep the compilation only if the entry is a source
	// whose current source was handed out for this kind.
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.entries[normalizeKey(id)]
	if !ok || entry.kind != memorySource {
		return
	}
	if kind == ImportKindJSON {
		if entry.compiledJSONAllowed {
			cached := mod
			entry.compiledJSON = &cached
		}
		return
	}
	if entry.compiledAllowed {
		entry.compiled = &CachedCompiled{Module: mod, HasTLA: hasTLA}
	}
}

// ---------------------------------------------------------------------------
// FsScope
// ---------------------------------------------------------------------------

// UnrestrictedFs returns a scope that allows any path the process can reach.
func UnrestrictedFs() FsScope {
	return FsScope{}
}

// RootsFs returns a scope confined to the given directories; symbolic links that lead out of them are refused.
func RootsFs(roots ...string) FsScope {
	return FsScope{restricted: true, roots: slices.Clone(roots)}
}

// scopeDenied reports a path a restricted scope refuses.
func scopeDenied(raw string) error {
	return fmt.Errorf("%s: outside the run's file system scope: %w", raw, fs.ErrPermission)
}

// existingAncestor splits path into its deepest existing ancestor and the missing segments below it.
func existingAncestor(path string) (string, []string) {
	// Climb from the path towards the root until a component exists, remembering
	// the names passed on the way.
	var missing []string
	current := path
	for {
		if _, err := os.Stat(current); err == nil {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
	slices.Reverse(missing)
	return current, missing
}

// resolveExisting canonicalizes the deepest existing ancestor of path and returns the missing segments below it.
func resolveExisting(path string) (string, []string, bool) {
	// Resolve the deepest existing ancestor through symlinks and return remaining missing segments.
	existing, missing := existingAncestor(path)
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", nil, false
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", nil, false
	}
	return resolved, missing, true
}

// canonicalizeLoose resolves the deepest existing ancestor of path through symbolic links and re-attaches the
// segments that do not exist yet.
func canonicalizeLoose(path string) (string, bool) {
	// Make the path absolute, canonicalize its deepest existing ancestor, and join
	// the missing segments back on.
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	resolved, missing, ok := resolveExisting(filepath.Clean(abs))
	if !ok {
		return "", false
	}
	for _, segment := range missing {
		resolved = filepath.Join(resolved, segment)
	}
	return resolved, true
}

// followLinks resolves path through every symbolic link, including dangling links among its missing
// segments, giving up after maxLinkHops links.
func followLinks(path string, hops int) (string, bool) {
	// Give up past the hop limit, canonicalize the existing ancestor, then walk
	// the missing segments looking for a dangling link.
	if hops > maxLinkHops {
		return "", false
	}
	resolved, missing, ok := resolveExisting(path)
	if !ok {
		return "", false
	}
	for index, segment := range missing {
		resolved = filepath.Join(resolved, segment)
		info, err := os.Lstat(resolved)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		// A dangling link: follow its target and resolve the remainder from there.
		target, err := os.Readlink(resolved)
		if err != nil {
			return "", false
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(resolved), target)
		}
		next := filepath.Join(append([]string{target}, missing[index+1:]...)...)
		return followLinks(filepath.Clean(next), hops+1)
	}
	return resolved, true
}

// underAnyRoot reports whether path is one of roots or lies beneath one of them.
func underAnyRoot(roots []string, path string) bool {
	for _, root := range roots {
		if isWithin(root, path) {
			return true
		}
	}
	return false
}

// isWithin reports whether path equals root or lies beneath it.
func isWithin(root, path string) bool {
	if path == root {
		return true
	}
	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(path, prefix)
}

// ---------------------------------------------------------------------------
// FsLoader
// ---------------------------------------------------------------------------

// FsResolver lets an embedder name the file a specifier refers to when the default rules do not describe it.
//
// It receives the referrer's file path (nil for the entry program) and the specifier, and answers the
// candidate path and true, or false to fall through to the default rules. Whatever it names is still confined
// to the loader's scope.
type FsResolver func(referrer *string, specifier string) (string, bool)

// fileStamp tells a changed file from an unchanged one without reading it.
type fileStamp struct {
	size     int64
	modified time.Time
}

// stampOf records a file's size and modification time.
func stampOf(info fs.FileInfo) fileStamp {
	return fileStamp{size: info.Size(), modified: info.ModTime()}
}

// equal reports whether two stamps describe the same file contents.
func (s fileStamp) equal(other fileStamp) bool {
	return s.size == other.size && s.modified.Equal(other.modified)
}

// fsCacheEntry is a file as the cache knew it, with what it compiled to as each kind of module.
type fsCacheEntry struct {
	stamp        fileStamp
	compiled     *CachedCompiled
	compiledJSON *CompiledModule
}

// InRoot creates a loader reading modules from root, which is also the only directory it may reach.
func InRoot(root string) (*FsLoader, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve root %q: %w", root, err)
	}
	return newFsLoader(absRoot, []string{absRoot}, RootsFs(absRoot)), nil
}

// InRoots creates a loader reading modules from several ordered roots, all confined by one scope. The first
// root is the base directory, and an earlier root shadows a later one.
func InRoots(roots []string) (*FsLoader, error) {
	if len(roots) == 0 {
		return nil, errors.New("at least one root directory is required")
	}
	absRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return nil, fmt.Errorf("resolve root %q: %w", root, err)
		}
		absRoots = append(absRoots, absRoot)
	}
	return newFsLoader(absRoots[0], absRoots, RootsFs(absRoots...)), nil
}

// newFsLoader builds a loader with the given configuration and empty caches.
func newFsLoader(baseDir string, roots []string, scope FsScope) *FsLoader {
	return &FsLoader{
		baseDir:  baseDir,
		roots:    roots,
		scope:    scope,
		cache:    make(map[string]*fsCacheEntry),
		idToPath: make(map[string]string),
		depsOf:   make(map[string]map[string]struct{}),
	}
}

// ---------------------------------------------------------------------------
// Shared helpers
// ---------------------------------------------------------------------------

// scopeDigest streams length-prefixed fields into a SHA-256 hash identifying a loader's scope.
type scopeDigest struct {
	h   hash.Hash
	num [8]byte
}

// newScopeDigest starts a digest prefixed with label and a NUL separator.
func newScopeDigest(label string) *scopeDigest {
	// Seed the SHA-256 stream with the scope label and a NUL separator.
	h := sha256.New()
	h.Write([]byte(label))
	h.Write([]byte{0})
	return &scopeDigest{h: h}
}

// count hashes a little-endian uint64 length or count.
func (d *scopeDigest) count(n int) {
	binary.LittleEndian.PutUint64(d.num[:], uint64(n))
	d.h.Write(d.num[:])
}

// text hashes a length-prefixed string.
func (d *scopeDigest) text(s string) {
	d.count(len(s))
	d.h.Write([]byte(s))
}

// flag hashes a boolean as a length-1 byte.
func (d *scopeDigest) flag(b bool) {
	d.count(1)
	if b {
		d.num[0] = 1
	} else {
		d.num[0] = 0
	}
	d.h.Write(d.num[:1])
}

// finish returns the hex-encoded SHA-256 digest.
func (d *scopeDigest) finish() string {
	return hex.EncodeToString(d.h.Sum(nil))
}

// canonicalOrClean returns path resolved through symbolic links where it exists, or cleaned lexically.
func canonicalOrClean(path string) string {
	if canonical, ok := canonicalizeLoose(path); ok {
		return canonical
	}
	return filepath.Clean(path)
}

// isMissing reports whether a stat error means the candidate simply does not exist.
func isMissing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// normalizeKey returns the key a memory module is stored and found under: forward slashes, no leading "./".
func normalizeKey(id string) string {
	id = strings.ReplaceAll(id, "\\", "/")
	return strings.TrimPrefix(id, "./")
}

// isRelativeSpecifier reports whether a specifier is written relative to the importing module.
func isRelativeSpecifier(specifier string) bool {
	return specifier == "." || specifier == ".." || strings.HasPrefix(specifier, "./") || strings.HasPrefix(specifier, "../")
}

// isBareSpecifier reports whether a specifier names a package or alias rather than a path.
func isBareSpecifier(specifier string) bool {
	return !strings.HasPrefix(specifier, ".") &&
		!strings.HasPrefix(specifier, "/") &&
		!strings.HasPrefix(specifier, "\\") &&
		!filepath.IsAbs(specifier)
}

// keyCandidates returns the memory keys a specifier may name, in the order they are tried.
func keyCandidates(base string) []string {
	// List the base itself, then the base with each module extension, then the
	// base with each index file.
	candidates := make([]string, 0, 1+len(moduleExtensions)+len(indexFiles))
	candidates = append(candidates, base)
	for _, extension := range moduleExtensions {
		candidates = append(candidates, base+extension)
	}
	for _, index := range indexFiles {
		candidates = append(candidates, base+index)
	}
	return candidates
}

// pathCandidates returns the file paths a specifier may name, in the order they are tried. A specifier that
// already ends in a known extension names exactly one path.
func pathCandidates(specifier string) []string {
	if knownExtensions[filepath.Ext(specifier)] {
		return []string{specifier}
	}
	return keyCandidates(specifier)
}

// resolveRelativeKey resolves a relative specifier lexically against the referrer's directory, refusing a
// ".." that climbs above the root of the memory tree.
func resolveRelativeKey(referrer *string, specifier string) (string, error) {
	var segments []string
	if referrer != nil {
		key := normalizeKey(*referrer)
		if slash := strings.LastIndexByte(key, '/'); slash >= 0 {
			for _, segment := range strings.Split(key[:slash], "/") {
				if segment != "" {
					segments = append(segments, segment)
				}
			}
		}
	}
	for _, segment := range strings.Split(specifier, "/") {
		switch segment {
		case "", ".":
		case "..":
			if len(segments) == 0 {
				return "", fmt.Errorf("Cannot resolve %q: escapes module root", specifier)
			}
			segments = segments[:len(segments)-1]
		default:
			segments = append(segments, segment)
		}
	}
	return strings.Join(segments, "/"), nil
}
