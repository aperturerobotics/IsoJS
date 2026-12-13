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
	m.mu.RLock()
	defer m.mu.RUnlock()

	// Hash entries in key order so the digest is deterministic.
	keys := make([]string, 0, len(m.entries))
	for key := range m.entries {
		keys = append(keys, key)
	}
	slices.Sort(keys)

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

// FsScope controls which file system paths a loader may read.
type FsScope struct {
	restricted bool
	roots      []string
}

// UnrestrictedFs returns a scope that allows any path the process can reach.
func UnrestrictedFs() FsScope {
	return FsScope{}
}

// RootsFs returns a scope confined to the given directories; symbolic links that lead out of them are refused.
func RootsFs(roots ...string) FsScope {
	return FsScope{restricted: true, roots: slices.Clone(roots)}
}

// IsRestricted reports whether the scope confines paths to its roots.
func (s FsScope) IsRestricted() bool {
	return s.restricted
}

// Roots returns a copy of the directories a restricted scope allows.
func (s FsScope) Roots() []string {
	return slices.Clone(s.roots)
}

// resolveRead resolves raw against cwd and, for a restricted scope, checks that the path, after following
// every symbolic link, stays inside one of the roots.
func (s FsScope) resolveRead(cwd, raw string) (string, error) {
	if !s.restricted {
		if filepath.IsAbs(raw) {
			return filepath.Clean(raw), nil
		}
		return filepath.Join(cwd, raw), nil
	}
	if strings.IndexByte(raw, 0) >= 0 {
		return "", scopeDenied(raw)
	}

	// Canonicalize the roots loosely so a root that does not exist yet still scopes its descendants.
	roots := s.canonicalRoots()
	if len(roots) == 0 {
		return "", scopeDenied(raw)
	}

	// Join lexically, then follow links so neither ".." nor a link can leave the roots.
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return "", scopeDenied(raw)
	}
	candidate := raw
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(absCwd, raw)
	}
	candidate = filepath.Clean(candidate)
	resolved, ok := followLinks(candidate, 0)
	if !ok || !underAnyRoot(roots, resolved) {
		return "", scopeDenied(raw)
	}
	return candidate, nil
}

// canonicalRoots returns the scope's roots with their existing prefixes resolved through symbolic links.
func (s FsScope) canonicalRoots() []string {
	roots := make([]string, 0, len(s.roots))
	for _, root := range s.roots {
		if canonical, ok := canonicalizeLoose(root); ok {
			roots = append(roots, canonical)
		}
	}
	return roots
}

// scopeDenied reports a path a restricted scope refuses.
func scopeDenied(raw string) error {
	return fmt.Errorf("%s: outside the run's file system scope: %w", raw, fs.ErrPermission)
}

// existingAncestor splits path into its deepest existing ancestor and the missing segments below it.
func existingAncestor(path string) (string, []string) {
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

// FsLoader loads modules from one or more ordered directories, confined to an FsScope.
//
// A file's compilation is kept until its size or modification time changes, or until a file it imports
// changes, so importing the same module twice compiles it once. It is safe for concurrent use.
type FsLoader struct {
	baseDir     string
	roots       []string
	scope       FsScope
	bareInRoots bool
	resolver    FsResolver

	mu sync.RWMutex
	// cache holds what each canonical file last compiled to.
	cache map[string]*fsCacheEntry
	// idToPath maps each module id handed out to its canonical path, so its relative imports resolve against it.
	idToPath map[string]string
	// depsOf records the canonical files each canonical file imports, so editing a leaf invalidates importers.
	depsOf map[string]map[string]struct{}

	cacheHits   atomic.Uint64
	cacheMisses atomic.Uint64
}

// NewFsLoader creates a loader reading modules from baseDir with every path confined to scope.
func NewFsLoader(baseDir string, scope FsScope) (*FsLoader, error) {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve base directory %q: %w", baseDir, err)
	}
	return newFsLoader(absBase, []string{absBase}, scope), nil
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

// reconfigured returns a copy of the loader's configuration, changed by apply, with empty caches.
func (f *FsLoader) reconfigured(apply func(*FsLoader)) *FsLoader {
	next := newFsLoader(f.baseDir, slices.Clone(f.roots), f.scope)
	next.bareInRoots = f.bareInRoots
	next.resolver = f.resolver
	apply(next)
	return next
}

// WithBareInRoots returns a loader that, when enabled, looks bare specifiers ("lib/util.js") up in its roots
// instead of leaving them to the host's own modules. The returned loader starts with an empty cache.
func (f *FsLoader) WithBareInRoots(enabled bool) *FsLoader {
	return f.reconfigured(func(next *FsLoader) { next.bareInRoots = enabled })
}

// WithResolver returns a loader that consults resolver before the default resolution rules. The returned
// loader starts with an empty cache.
func (f *FsLoader) WithResolver(resolver FsResolver) *FsLoader {
	return f.reconfigured(func(next *FsLoader) { next.resolver = resolver })
}

// BaseDir returns the directory ids are reported relative to and the primary root.
func (f *FsLoader) BaseDir() string {
	return f.baseDir
}

// Roots returns the ordered directories specifiers are looked up in.
func (f *FsLoader) Roots() []string {
	return slices.Clone(f.roots)
}

// Scope returns the file system scope every path is confined to.
func (f *FsLoader) Scope() FsScope {
	return f.scope
}

// CacheHits returns how many imports an unchanged file's cached compilation answered.
func (f *FsLoader) CacheHits() uint64 {
	return f.cacheHits.Load()
}

// CacheMisses returns how many imports had to read a file for compilation.
func (f *FsLoader) CacheMisses() uint64 {
	return f.cacheMisses.Load()
}

// ClearCache forgets every compilation, so the next import of each file reads it again.
func (f *FsLoader) ClearCache() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.cache)
	clear(f.depsOf)
}

// ScopeID returns a digest identifying the loader's scope, base directory and resolution configuration.
func (f *FsLoader) ScopeID() (string, bool) {
	digest := newScopeDigest(fsScopeLabel)
	if f.scope.restricted {
		digest.text("fs:roots")
		roots := make([]string, 0, len(f.scope.roots))
		for _, root := range f.scope.roots {
			roots = append(roots, canonicalOrClean(root))
		}
		slices.Sort(roots)
		digest.count(len(roots))
		for _, root := range roots {
			digest.text(root)
		}
	} else {
		digest.text("fs:unrestricted")
	}
	digest.text(f.canonicalBase())

	// Non-default configuration changes what the loader answers, so it is part of the identity; a loader of
	// the default shape hashes without it.
	if f.bareInRoots || f.resolver != nil || len(f.roots) != 1 || f.roots[0] != f.baseDir {
		digest.text("fs-loader:configuration")
		digest.count(len(f.roots))
		for _, root := range f.roots {
			digest.text(canonicalOrClean(root))
		}
		digest.flag(f.bareInRoots)
		digest.flag(f.resolver != nil)
	}
	return digest.finish(), true
}

// Load resolves and loads specifier as a JavaScript import.
func (f *FsLoader) Load(referrer *string, specifier string) (*LoadedModule, error) {
	return f.loadForKind(referrer, specifier, ImportKindJS, nil)
}

// LoadWithContext resolves and loads specifier for the import kind ctx carries, caching JSON separately.
func (f *FsLoader) LoadWithContext(referrer *string, specifier string, ctx *LoadContext) (*LoadedModule, error) {
	kind := ImportKindJS
	if ctx != nil {
		ctx.MarkKindAware()
		kind = ctx.Kind()
	}
	return f.loadForKind(referrer, specifier, kind, ctx)
}

// loadForKind applies the resolver, bare-specifier and relative-path rules in order, then loads the file.
func (f *FsLoader) loadForKind(referrer *string, specifier string, kind ImportKind, ctx *LoadContext) (*LoadedModule, error) {
	// Refuse specifiers that can never name a module file.
	if strings.IndexByte(specifier, 0) >= 0 {
		return nil, fmt.Errorf("Cannot import %q: the path contains a NUL byte", specifier)
	}
	if strings.HasPrefix(specifier, fileURLPrefix) {
		return nil, fmt.Errorf("Cannot import %q: file: URLs are not allowed", specifier)
	}

	// An embedder's resolver gets the first say, confined like any default resolution.
	if f.resolver != nil {
		referrerPath, cwd := f.resolverContext(referrer)
		if candidate, ok := f.resolver(referrerPath, specifier); ok {
			canonical, info, err := f.resolveConfinedFile(cwd, candidate, specifier)
			if err != nil {
				return nil, err
			}
			return f.loadAt(referrer, canonical, info, kind, ctx)
		}
	}

	// Bare specifiers fall through to the host unless the roots are configured to answer them.
	if isBareSpecifier(specifier) {
		if strings.HasPrefix(specifier, stdSpecifierPrefix) || strings.HasPrefix(specifier, nodeSpecifierPrefix) || !f.bareInRoots {
			return nil, nil
		}
		canonical, info, found, err := f.findInDirs(f.roots, specifier)
		if err != nil || !found {
			return nil, err
		}
		return f.loadAt(referrer, canonical, info, kind, ctx)
	}

	// Relative and absolute paths must name a file.
	canonical, info, found, err := f.findInDirs(f.referrerDirs(referrer), specifier)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("Module not found: %q", specifier)
	}
	return f.loadAt(referrer, canonical, info, kind, ctx)
}

// resolverContext returns the referrer's path as a resolver sees it and the directory its candidates resolve in.
func (f *FsLoader) resolverContext(referrer *string) (*string, string) {
	if referrer == nil {
		return nil, f.baseDir
	}
	f.mu.RLock()
	referrerPath, known := f.idToPath[*referrer]
	f.mu.RUnlock()
	if !known {
		referrerPath = filepath.Join(f.baseDir, *referrer)
	}
	return &referrerPath, filepath.Dir(referrerPath)
}

// referrerDirs returns the directories a relative specifier is tried in: the referrer's own directory, or,
// for an entry or a referrer the loader never handed out, its position under each root.
func (f *FsLoader) referrerDirs(referrer *string) []string {
	if referrer == nil {
		return slices.Clone(f.roots)
	}
	f.mu.RLock()
	referrerPath, known := f.idToPath[*referrer]
	f.mu.RUnlock()
	if known {
		return []string{filepath.Dir(referrerPath)}
	}
	dirs := make([]string, 0, len(f.roots))
	for _, root := range f.roots {
		dirs = append(dirs, filepath.Dir(filepath.Join(root, *referrer)))
	}
	return dirs
}

// findInDirs returns the first readable candidate file for specifier across dirs, in order.
func (f *FsLoader) findInDirs(dirs []string, specifier string) (string, fs.FileInfo, bool, error) {
	for _, dir := range dirs {
		canonical, info, found, err := f.findIn(dir, specifier)
		if err != nil || found {
			return canonical, info, found, err
		}
	}
	return "", nil, false, nil
}

// findIn returns the first candidate under dir that names a regular file, by canonical path. A scope
// violation is an error rather than a missing file, so a forbidden reach is never hidden.
func (f *FsLoader) findIn(dir, specifier string) (string, fs.FileInfo, bool, error) {
	for _, candidate := range pathCandidates(specifier) {
		resolved, err := f.scope.resolveRead(dir, candidate)
		if err != nil {
			return "", nil, false, err
		}
		info, err := os.Stat(resolved)
		if err != nil {
			if isMissing(err) {
				continue
			}
			return "", nil, false, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		canonical, err := f.canonicalConfined(dir, resolved)
		if err != nil {
			return "", nil, false, err
		}
		return canonical, info, true, nil
	}
	return "", nil, false, nil
}

// resolveConfinedFile confines and checks a candidate a resolver named, so a custom specifier reaches no
// further than a default one.
func (f *FsLoader) resolveConfinedFile(cwd, candidate, specifier string) (string, fs.FileInfo, error) {
	resolved, err := f.scope.resolveRead(cwd, candidate)
	if err != nil {
		return "", nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		if isMissing(err) {
			return "", nil, fmt.Errorf("Module not found: %q", specifier)
		}
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("Module not found: %q", specifier)
	}
	canonical, err := f.canonicalConfined(cwd, resolved)
	if err != nil {
		return "", nil, err
	}
	return canonical, info, nil
}

// canonicalConfined resolves a found file through its symbolic links and re-checks the result against the
// scope, guarding against a link that appears between the scope's check and the read.
func (f *FsLoader) canonicalConfined(cwd, resolved string) (string, error) {
	canonical, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return "", err
	}
	if canonical, err = filepath.Abs(canonical); err != nil {
		return "", err
	}
	if _, err := f.scope.resolveRead(cwd, canonical); err != nil {
		return "", err
	}
	return canonical, nil
}

// canonicalBase returns the base directory in a form comparable with canonical file paths.
func (f *FsLoader) canonicalBase() string {
	return canonicalOrClean(f.baseDir)
}

// idOf returns the id a run knows a file by: its slash-separated path relative to the base directory when it
// lies beneath it, and its canonical path otherwise.
func (f *FsLoader) idOf(canonical string) string {
	base := f.canonicalBase()
	if canonical != base && isWithin(base, canonical) {
		if relative, err := filepath.Rel(base, canonical); err == nil {
			return filepath.ToSlash(relative)
		}
	}
	return canonical
}

// depsUnchanged reports whether every transitive dependency recorded for root still matches its cached stamp.
// The caller must not hold f.mu.
func (f *FsLoader) depsUnchanged(root string) bool {
	// Snapshot the dependency graph and the expected stamps under the read lock.
	f.mu.RLock()
	if _, ok := f.depsOf[root]; !ok {
		f.mu.RUnlock()
		return true
	}
	snapshot := make(map[string][]string, len(f.depsOf))
	expected := make(map[string]fileStamp, len(f.cache))
	for path, deps := range f.depsOf {
		for dep := range deps {
			snapshot[path] = append(snapshot[path], dep)
		}
	}
	for path, entry := range f.cache {
		expected[path] = entry.stamp
	}
	f.mu.RUnlock()

	// Walk every reachable dependency once, comparing its stamp on disk with the cached one.
	visited := map[string]bool{root: true}
	stack := slices.Clone(snapshot[root])
	for len(stack) > 0 {
		dep := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[dep] {
			continue
		}
		visited[dep] = true
		want, ok := expected[dep]
		if !ok {
			return false
		}
		info, err := os.Stat(dep)
		if err != nil || !stampOf(info).equal(want) {
			return false
		}
		stack = append(stack, snapshot[dep]...)
	}
	return true
}

// loadAt records the file the resolution settled on, answers from the cache when the file and its
// dependencies are unchanged, and otherwise reads the file for compilation.
func (f *FsLoader) loadAt(referrer *string, canonical string, info fs.FileInfo, kind ImportKind, ctx *LoadContext) (*LoadedModule, error) {
	id := f.idOf(canonical)
	preStamp := stampOf(info)

	// Record the id and the importing edge, then look for a compilation of the requested kind.
	f.mu.Lock()
	if referrer != nil {
		if referrerPath, ok := f.idToPath[*referrer]; ok {
			deps := f.depsOf[referrerPath]
			if deps == nil {
				deps = make(map[string]struct{})
				f.depsOf[referrerPath] = deps
			}
			deps[canonical] = struct{}{}
		}
	}
	f.idToPath[id] = canonical
	var cachedJSON *CompiledModule
	var cachedJS *CachedCompiled
	if entry, ok := f.cache[canonical]; ok && entry.stamp.equal(preStamp) {
		cachedJSON, cachedJS = entry.compiledJSON, entry.compiled
	}
	f.mu.Unlock()

	if kind == ImportKindJSON && cachedJSON != nil {
		f.cacheHits.Add(1)
		if ctx != nil {
			ctx.MarkCachedJSON()
		}
		return &LoadedModule{Kind: LoadedCompiled, ID: id, Module: *cachedJSON}, nil
	}
	if kind != ImportKindJSON && cachedJS != nil && f.depsUnchanged(canonical) {
		f.cacheHits.Add(1)
		return &LoadedModule{Kind: LoadedCompiled, ID: id, Module: cachedJS.Module, HasTLA: cachedJS.HasTLA}, nil
	}

	// Read the file and record its stamp, unless it changed while being read.
	f.cacheMisses.Add(1)
	raw, err := os.ReadFile(canonical)
	if err != nil {
		return nil, err
	}
	postInfo, postErr := os.Stat(canonical)
	f.mu.Lock()
	if postErr == nil && stampOf(postInfo).equal(preStamp) {
		if entry, ok := f.cache[canonical]; ok && entry.stamp.equal(preStamp) {
			// A compilation of the other kind for these same bytes stays; only the kind that missed is cleared.
			if kind == ImportKindJSON {
				entry.compiledJSON = nil
			} else {
				entry.compiled = nil
			}
		} else {
			f.cache[canonical] = &fsCacheEntry{stamp: preStamp}
		}
	} else {
		delete(f.cache, canonical)
	}
	f.mu.Unlock()

	extension := filepath.Ext(canonical)
	return &LoadedModule{
		Kind:       LoadedSource,
		ID:         id,
		Code:       string(raw),
		TypeScript: extension == ".ts" || extension == ".mts",
	}, nil
}

// OnCompiled caches a JavaScript compilation of the file known as id.
func (f *FsLoader) OnCompiled(id string, mod CompiledModule, hasTLA bool) {
	f.OnCompiledWithKind(ImportKindJS, id, mod, hasTLA)
}

// OnCompiledWithKind caches a compilation of the file known as id for the given import kind, provided the file
// on disk still matches the stamp recorded when its bytes were read.
func (f *FsLoader) OnCompiledWithKind(kind ImportKind, id string, mod CompiledModule, hasTLA bool) {
	f.mu.RLock()
	canonical, ok := f.idToPath[id]
	f.mu.RUnlock()
	if !ok {
		return
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return
	}
	current := stampOf(info)

	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.cache[canonical]
	if !ok || !entry.stamp.equal(current) {
		return
	}
	if kind == ImportKindJSON {
		cached := mod
		entry.compiledJSON = &cached
		return
	}
	entry.compiled = &CachedCompiled{Module: mod, HasTLA: hasTLA}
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
