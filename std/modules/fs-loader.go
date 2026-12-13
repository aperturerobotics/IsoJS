package modules

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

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

// reconfigured returns a copy of the loader's configuration, changed by apply, with empty caches.
func (f *FsLoader) reconfigured(apply func(*FsLoader)) *FsLoader {
	// Copy the configuration into a fresh loader, let apply change it, and return
	// it.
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
	// Hash the scope: the sorted canonical roots of a restricted scope, or a
	// marker for an unrestricted one, then the canonical base directory.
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
	// Return no referrer path and the base directory for an entry, otherwise the
	// path the loader recorded for the referrer id, or the id joined onto the base
	// directory when it is unknown.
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
	// Try each root for an entry, and otherwise use the directory of the path the
	// loader recorded for the referrer id.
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
	// Check the candidate against the scope, then stat it and reject anything
	// missing or not a regular file as an unknown module.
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
	// Follow the file's symbolic links to its real path and check that path
	// against the scope again.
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
	// Name the file by its id and take its stamp before reading anything.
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

	// Answer from the cache when it holds a compilation of the requested kind: a
	// JSON one for a JSON import, and a JavaScript one whose dependencies are
	// unchanged otherwise.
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

	// Return the source, flagged as TypeScript for a .ts or .mts extension.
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
	// Look up the path the id was handed out for and stat it, ignoring ids this
	// loader never issued.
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

	// Store the compilation under the lock, only if the file's stamp still matches
	// the one recorded when it was read.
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
