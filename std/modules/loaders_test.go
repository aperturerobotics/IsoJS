package modules

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// realDir returns a fresh temporary directory with its symbolic links resolved.
func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// putFile writes content to path, creating its parent directories.
func putFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// rewrite changes a file's contents and pushes its modification time forward so its stamp differs.
func rewrite(t *testing.T, path, content string) {
	t.Helper()
	putFile(t, path, content)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func strPtr(s string) *string { return &s }

func mustLoad(t *testing.T, l ModuleLoader, referrer *string, specifier string) *LoadedModule {
	t.Helper()
	got, err := l.Load(referrer, specifier)
	if err != nil {
		t.Fatalf("Load(%q): %v", specifier, err)
	}
	if got == nil {
		t.Fatalf("Load(%q): fell through", specifier)
	}
	return got
}

func TestMemoryLoaderBuildersAndResolution(t *testing.T) {
	mod := CompiledModule{Name: "pre", Code: "pre code"}
	val := HostValue{Kind: HostString, Str: "host"}
	m := NewMemoryLoader().
		WithSource("./a.js", "export const a = 1;").
		WithTS("lib/t.ts", "export const t: number = 1;").
		WithSource("pkg/index.js", "export default 1;").
		WithSource("lib\\win.js", "win").
		WithCompiled("pre.js", mod, true).
		WithValue("host:ns", val)

	// Keys are normalized and found with or without their extension.
	if got := mustLoad(t, m, nil, "a"); got.Kind != LoadedSource || got.Code != "export const a = 1;" || got.ID != "./a.js" || got.TypeScript {
		t.Fatalf("a = %+v", got)
	}
	if got := mustLoad(t, m, nil, "./a.js"); got.Kind != LoadedSource {
		t.Fatal("a.js with ./ prefix")
	}
	if got := mustLoad(t, m, nil, "lib/t"); !got.TypeScript {
		t.Fatal("TypeScript entries should say so")
	}
	if got := mustLoad(t, m, nil, "pkg"); got.ID != "pkg/index.js" {
		t.Fatalf("directory index = %+v", got)
	}
	if got := mustLoad(t, m, nil, "lib/win.js"); got.Code != "win" {
		t.Fatal("backslash ids should normalize")
	}

	// Precompiled modules and values are handed out as stored.
	if got := mustLoad(t, m, nil, "pre"); got.Kind != LoadedCompiled || got.Module.Name != "pre" || !got.HasTLA {
		t.Fatalf("compiled = %+v", got)
	}
	if got := mustLoad(t, m, nil, "host:ns"); got.Kind != LoadedValue || got.Value.Str != "host" {
		t.Fatalf("value = %+v", got)
	}

	// Relative specifiers resolve against the referrer's directory.
	if got := mustLoad(t, m, strPtr("lib/x.js"), "./t"); got.ID != "lib/t.ts" {
		t.Fatalf("relative = %+v", got)
	}
	if got := mustLoad(t, m, strPtr("lib/deep/x.js"), "../../a.js"); got.ID != "./a.js" {
		t.Fatalf("parent = %+v", got)
	}
	if got := mustLoad(t, m, strPtr("lib\\x.js"), "./win"); got.Code != "win" {
		t.Fatal("backslash referrer should normalize")
	}

	// An unknown bare specifier falls through; an unknown relative one is missing.
	if got, err := m.Load(nil, "unknown"); got != nil || err != nil {
		t.Fatalf("bare miss = %+v %v", got, err)
	}
	if _, err := m.Load(nil, "./nope"); err == nil || !strings.Contains(err.Error(), "Module not found") {
		t.Fatalf("relative miss err = %v", err)
	}

	// A relative specifier may not climb above the root.
	if _, err := m.Load(strPtr("a.js"), "../x.js"); err == nil || !strings.Contains(err.Error(), "escapes module root") {
		t.Fatalf("escape err = %v", err)
	}
}

func TestMemoryLoaderCompilationCache(t *testing.T) {
	m := NewMemoryLoader().InsertSource("a.js", "a").InsertSource("b.js", "b")
	compiled := CompiledModule{Name: "a.js", Code: "compiled a"}

	// A compilation reported before the source was handed out is ignored.
	m.OnCompiled("a.js", compiled, false)
	if got := mustLoad(t, m, nil, "a.js"); got.Kind != LoadedSource {
		t.Fatal("unrequested compilation should not be cached")
	}
	if m.CacheMisses() != 1 || m.CacheHits() != 0 {
		t.Fatalf("misses=%d hits=%d", m.CacheMisses(), m.CacheHits())
	}

	// After a hand-out, the compilation answers the next import.
	m.OnCompiled("./a.js", compiled, true)
	got := mustLoad(t, m, nil, "a.js")
	if got.Kind != LoadedCompiled || got.Module.Code != "compiled a" || !got.HasTLA {
		t.Fatalf("cached = %+v", got)
	}
	if m.CacheHits() != 1 {
		t.Fatal("cache hit not counted")
	}

	// Any insertion drops every compilation.
	m.InsertSource("c.js", "c")
	if got := mustLoad(t, m, nil, "a.js"); got.Kind != LoadedSource {
		t.Fatal("insert should invalidate compilations")
	}
	m.OnCompiled("a.js", compiled, false)
	m.ClearCache()
	if got := mustLoad(t, m, nil, "a.js"); got.Kind != LoadedSource {
		t.Fatal("ClearCache should invalidate compilations")
	}

	// JSON compilations are cached separately and marked on the context.
	ctx := &LoadContext{kind: ImportKindJSON}
	if got, err := m.LoadWithContext(nil, "b.js", ctx); err != nil || got.Kind != LoadedSource || !ctx.kindAware {
		t.Fatalf("json miss = %+v %v", got, err)
	}
	m.OnCompiledWithKind(ImportKindJSON, "b.js", CompiledModule{Code: "json b"}, true)
	if got := mustLoad(t, m, nil, "b.js"); got.Kind != LoadedSource {
		t.Fatal("a JSON compilation should not answer a JS import")
	}
	ctx = &LoadContext{kind: ImportKindJSON}
	got, err := m.LoadWithContext(nil, "b.js", ctx)
	if err != nil || got.Kind != LoadedCompiled || got.Module.Code != "json b" || got.HasTLA || !ctx.cachedJSON {
		t.Fatalf("json hit = %+v %v", got, err)
	}

	// A nil context loads as JavaScript.
	if got, err := m.LoadWithContext(nil, "c.js", nil); err != nil || got.Kind != LoadedSource {
		t.Fatalf("nil ctx = %+v %v", got, err)
	}

	// A JSON compilation not requested as JSON, or for an unknown or non-source id, is ignored.
	fresh := NewMemoryLoader().InsertSource("j.json", "{}").InsertCompiled("pre.js", CompiledModule{Code: "pre"}, false)
	fresh.OnCompiledWithKind(ImportKindJSON, "j.json", CompiledModule{Code: "x"}, false)
	if got, _ := fresh.LoadWithContext(nil, "j.json", &LoadContext{kind: ImportKindJSON}); got.Kind != LoadedSource {
		t.Fatal("unrequested JSON compilation should be ignored")
	}
	fresh.OnCompiled("missing.js", CompiledModule{}, false)
	fresh.OnCompiled("pre.js", CompiledModule{Code: "other"}, false)
	if got := mustLoad(t, fresh, nil, "pre.js"); got.Module.Code != "pre" {
		t.Fatal("a precompiled module should not be replaced")
	}
}

func TestMemoryLoaderScope(t *testing.T) {
	build := func() *MemoryLoader {
		return NewMemoryLoader().
			InsertSource("b.js", "b").
			InsertTS("a.ts", "a").
			InsertCompiled("c.js", CompiledModule{Name: "c", Code: "c", TypeScript: true}, true).
			InsertValue("v", HostValue{Kind: HostNumber, Num: 1})
	}

	// The digest is stable and does not depend on insertion order.
	base := build().Scope()
	if len(base) != 64 || base != build().Scope() {
		t.Fatal("scope should be a stable sha256 hex digest")
	}
	reordered := NewMemoryLoader().
		InsertValue("v", HostValue{}).
		InsertCompiled("c.js", CompiledModule{Name: "c", Code: "c", TypeScript: true}, true).
		InsertTS("a.ts", "a").
		InsertSource("b.js", "b")
	if reordered.Scope() != base {
		t.Fatal("insertion order should not change the scope")
	}
	if id, ok := build().ScopeID(); !ok || id != base {
		t.Fatal("ScopeID should report the scope")
	}

	// Every stored attribute changes the digest.
	variants := map[string]*MemoryLoader{
		"source text": build().InsertSource("b.js", "B"),
		"ts flag":     build().InsertSource("a.ts", "a"),
		"tla":         build().InsertCompiled("c.js", CompiledModule{Name: "c", Code: "c", TypeScript: true}, false),
		"module ts":   build().InsertCompiled("c.js", CompiledModule{Name: "c", Code: "c"}, true),
		"module name": build().InsertCompiled("c.js", CompiledModule{Name: "d", Code: "c", TypeScript: true}, true),
		"kind":        build().InsertSource("v", ""),
		"extra":       build().InsertValue("w", HostValue{}),
	}
	for name, l := range variants {
		if l.Scope() == base {
			t.Fatalf("%s should change the scope", name)
		}
	}
	if NewMemoryLoader().Scope() == base {
		t.Fatal("an empty loader has its own scope")
	}
}

func TestFsScopeConfiguration(t *testing.T) {
	// The unrestricted scope has no roots and joins relative paths to the cwd.
	open := UnrestrictedFs()
	if open.IsRestricted() || open.Roots() != nil {
		t.Fatal("unrestricted scope")
	}
	if got, err := open.resolveRead("/base", "x/y.js"); err != nil || got != filepath.Join("/base", "x/y.js") {
		t.Fatalf("relative = %q %v", got, err)
	}
	if got, err := open.resolveRead("/base", "/abs/../z.js"); err != nil || got != "/z.js" {
		t.Fatalf("absolute = %q %v", got, err)
	}

	// A restricted scope keeps a copy of its roots.
	roots := []string{"/r1", "/r2"}
	s := RootsFs(roots...)
	roots[0] = "/changed"
	if !s.IsRestricted() || !slices.Equal(s.Roots(), []string{"/r1", "/r2"}) {
		t.Fatalf("roots = %v", s.Roots())
	}
	out := s.Roots()
	out[0] = "/mutated"
	if s.Roots()[0] != "/r1" {
		t.Fatal("Roots should return a copy")
	}
}

func TestFsScopeConfinement(t *testing.T) {
	dir := realDir(t)
	root := filepath.Join(dir, "root")
	outside := filepath.Join(dir, "outside")
	putFile(t, filepath.Join(root, "in.js"), "in")
	putFile(t, filepath.Join(outside, "secret.js"), "secret")
	s := RootsFs(root)
	denied := func(err error) bool { return err != nil && errors.Is(err, fs.ErrPermission) }

	// Paths inside the root, existing or not, are allowed.
	if got, err := s.resolveRead(root, "in.js"); err != nil || got != filepath.Join(root, "in.js") {
		t.Fatalf("inside = %q %v", got, err)
	}
	if _, err := s.resolveRead(root, "new/deeper/file.js"); err != nil {
		t.Fatalf("missing inside = %v", err)
	}
	if _, err := s.resolveRead(root, root); err != nil {
		t.Fatal("the root itself is inside")
	}

	// NUL bytes, "..", and absolute paths outside are refused.
	for _, raw := range []string{"a\x00b", "../outside/secret.js", filepath.Join(outside, "secret.js")} {
		if _, err := s.resolveRead(root, raw); !denied(err) {
			t.Fatalf("%q should be denied, got %v", raw, err)
		}
	}

	// A scope without roots refuses everything.
	if _, err := RootsFs().resolveRead(root, "in.js"); !denied(err) {
		t.Fatal("no roots should deny")
	}

	// A sibling sharing the root's prefix is outside it.
	putFile(t, filepath.Join(dir, "rootx", "f.js"), "x")
	if _, err := s.resolveRead(root, filepath.Join(dir, "rootx", "f.js")); !denied(err) {
		t.Fatal("a prefix sibling is outside")
	}

	// Links that stay inside are followed; links that leave are refused.
	mustLink(t, filepath.Join(root, "in.js"), filepath.Join(root, "alias.js"))
	mustLink(t, filepath.Join(outside, "secret.js"), filepath.Join(root, "escape.js"))
	mustLink(t, outside, filepath.Join(root, "outdir"))
	if _, err := s.resolveRead(root, "alias.js"); err != nil {
		t.Fatalf("inside link = %v", err)
	}
	for _, raw := range []string{"escape.js", "outdir/secret.js", "outdir/missing/new.js"} {
		if _, err := s.resolveRead(root, raw); !denied(err) {
			t.Fatalf("%q should be denied, got %v", raw, err)
		}
	}

	// Dangling links are followed to where they would point.
	mustLink(t, filepath.Join(outside, "notyet"), filepath.Join(root, "dangling-out"))
	mustLink(t, filepath.Join(root, "later"), filepath.Join(root, "dangling-in"))
	mustLink(t, "relative-later", filepath.Join(root, "dangling-rel"))
	if _, err := s.resolveRead(root, "dangling-out/x.js"); !denied(err) {
		t.Fatalf("dangling escape should be denied, got %v", err)
	}
	if _, err := s.resolveRead(root, "dangling-in/x.js"); err != nil {
		t.Fatalf("dangling inside = %v", err)
	}
	if _, err := s.resolveRead(root, "dangling-rel/x.js"); err != nil {
		t.Fatalf("relative dangling inside = %v", err)
	}

	// A loop of dangling links gives up rather than spinning.
	mustLink(t, filepath.Join(root, "loop-b"), filepath.Join(root, "loop-a"))
	mustLink(t, filepath.Join(root, "loop-a"), filepath.Join(root, "loop-b"))
	if _, err := s.resolveRead(root, "loop-a/x.js"); !denied(err) {
		t.Fatalf("link loop should be denied, got %v", err)
	}
	if _, ok := followLinks(filepath.Join(root, "in.js"), maxLinkHops+1); ok {
		t.Fatal("too many hops should fail")
	}
}

func TestFsScopeLooseRoots(t *testing.T) {
	dir := realDir(t)

	// A root that does not exist yet still scopes its descendants.
	future := filepath.Join(dir, "future", "root")
	s := RootsFs(future)
	if _, err := s.resolveRead(future, "a/b.js"); err != nil {
		t.Fatalf("future root = %v", err)
	}
	if _, err := s.resolveRead(future, "../../elsewhere.js"); err == nil {
		t.Fatal("escape from a future root should be denied")
	}

	// A root reached through a link is canonicalized, keeping its missing tail.
	real := filepath.Join(dir, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	mustLink(t, real, filepath.Join(dir, "link"))
	got, ok := canonicalizeLoose(filepath.Join(dir, "link", "missing", "x"))
	if !ok || got != filepath.Join(real, "missing", "x") {
		t.Fatalf("canonicalizeLoose = %q %v", got, ok)
	}
	putFile(t, filepath.Join(real, "f.js"), "f")
	if _, err := RootsFs(filepath.Join(dir, "link")).resolveRead(real, "f.js"); err != nil {
		t.Fatalf("linked root = %v", err)
	}

	// The deepest existing ancestor splits off the missing segments.
	anc, missing := existingAncestor(filepath.Join(real, "a", "b"))
	if anc != real || !slices.Equal(missing, []string{"a", "b"}) {
		t.Fatalf("existingAncestor = %q %v", anc, missing)
	}

	// canonicalOrClean falls back to a lexical clean only when nothing resolves.
	if got := canonicalOrClean(filepath.Join(dir, "link", ".", "x")); got != filepath.Join(real, "x") {
		t.Fatalf("canonicalOrClean = %q", got)
	}
	if !isWithin("/", "/x") || isWithin("/a", "/ab") || !isWithin("/a", "/a") {
		t.Fatal("isWithin")
	}
}

func mustLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestFsLoaderConstructorsAndAccessors(t *testing.T) {
	dir := realDir(t)

	// NewFsLoader keeps its scope and makes the base absolute.
	f, err := NewFsLoader(dir, UnrestrictedFs())
	if err != nil {
		t.Fatal(err)
	}
	if f.BaseDir() != dir || !slices.Equal(f.Roots(), []string{dir}) || f.Scope().IsRestricted() {
		t.Fatalf("NewFsLoader = %q %v", f.BaseDir(), f.Roots())
	}
	f.Roots()[0] = "/mutated"
	if f.Roots()[0] != dir {
		t.Fatal("Roots should return a copy")
	}
	wd, _ := os.Getwd()
	if rel, _ := NewFsLoader(".", UnrestrictedFs()); rel.BaseDir() != wd {
		t.Fatalf("relative base = %q", rel.BaseDir())
	}

	// InRoot confines to its one root.
	r, err := InRoot(dir)
	if err != nil || !r.Scope().IsRestricted() || !slices.Equal(r.Scope().Roots(), []string{dir}) {
		t.Fatalf("InRoot = %+v %v", r, err)
	}

	// InRoots needs a root; the first is the base.
	if _, err := InRoots(nil); err == nil {
		t.Fatal("InRoots without roots should fail")
	}
	second := filepath.Join(dir, "second")
	rs, err := InRoots([]string{dir, second})
	if err != nil || rs.BaseDir() != dir || !slices.Equal(rs.Roots(), []string{dir, second}) || len(rs.Scope().Roots()) != 2 {
		t.Fatalf("InRoots = %+v %v", rs, err)
	}

	// Reconfiguring returns a new loader with the same configuration and an empty cache.
	putFile(t, filepath.Join(dir, "a.js"), "a")
	mustLoad(t, r, nil, "./a.js")
	resolver := func(*string, string) (string, bool) { return "", false }
	next := r.WithBareInRoots(true).WithResolver(resolver)
	if !next.bareInRoots || next.resolver == nil || r.bareInRoots || r.resolver != nil {
		t.Fatal("reconfiguring should not change the original")
	}
	if len(next.idToPath) != 0 || len(next.cache) != 0 || next.CacheMisses() != 0 {
		t.Fatal("a reconfigured loader starts empty")
	}
	if next.BaseDir() != r.BaseDir() || !slices.Equal(next.Roots(), r.Roots()) {
		t.Fatal("a reconfigured loader keeps its roots")
	}
}

func TestFsLoaderScopeID(t *testing.T) {
	dir := realDir(t)
	other := filepath.Join(dir, "other")
	base, _ := InRoot(dir)
	id, ok := base.ScopeID()
	if !ok || len(id) != 64 {
		t.Fatal("ScopeID should be a digest")
	}

	// The same configuration hashes the same.
	again, _ := InRoot(dir)
	if again2, _ := again.ScopeID(); again2 != id {
		t.Fatal("ScopeID should be stable")
	}

	// Scope, base, roots, bare lookup and a resolver all change it.
	open, _ := NewFsLoader(dir, UnrestrictedFs())
	moved, _ := InRoot(other)
	multi, _ := InRoots([]string{dir, other})
	resolved := base.WithResolver(func(*string, string) (string, bool) { return "", false })
	variants := map[string]*FsLoader{
		"unrestricted": open,
		"other base":   moved,
		"two roots":    multi,
		"bare":         base.WithBareInRoots(true),
		"resolver":     resolved,
		"wider scope":  newFsLoader(dir, []string{dir}, RootsFs(dir, other)),
	}
	seen := map[string]string{"base": id}
	for name, l := range variants {
		got, _ := l.ScopeID()
		for prev, prevID := range seen {
			if got == prevID {
				t.Fatalf("%s hashes like %s", name, prev)
			}
		}
		seen[name] = got
	}

	// Roots are compared canonically and in sorted order.
	swapped := newFsLoader(dir, []string{dir}, RootsFs(other, dir))
	if a, _ := swapped.ScopeID(); a != seen["wider scope"] {
		t.Fatal("scope roots should be order independent")
	}
}

func TestFsLoaderResolution(t *testing.T) {
	dir := realDir(t)
	putFile(t, filepath.Join(dir, "main.js"), "main")
	putFile(t, filepath.Join(dir, "typed.ts"), "typed")
	putFile(t, filepath.Join(dir, "mod.mts"), "mts")
	putFile(t, filepath.Join(dir, "pkg", "index.js"), "pkg")
	putFile(t, filepath.Join(dir, "lib", "a.js"), "a")
	putFile(t, filepath.Join(dir, "lib", "b.js"), "b")
	putFile(t, filepath.Join(dir, "data.json"), "{}")
	if err := os.MkdirAll(filepath.Join(dir, "dir.js"), 0o755); err != nil {
		t.Fatal(err)
	}
	f, _ := InRoot(dir)

	// Extensions and index files are tried in order.
	if got := mustLoad(t, f, nil, "./main"); got.ID != "main.js" || got.Code != "main" || got.TypeScript {
		t.Fatalf("main = %+v", got)
	}
	if got := mustLoad(t, f, nil, "./typed"); !got.TypeScript || got.ID != "typed.ts" {
		t.Fatalf("typed = %+v", got)
	}
	if got := mustLoad(t, f, nil, "./mod.mts"); !got.TypeScript {
		t.Fatal(".mts is TypeScript")
	}
	if _, err := f.Load(nil, "./mod"); err == nil {
		t.Fatal(".mts is not appended to a bare name")
	}
	if got := mustLoad(t, f, nil, "./pkg"); got.ID != "pkg/index.js" {
		t.Fatalf("pkg = %+v", got)
	}
	if got := mustLoad(t, f, nil, filepath.Join(dir, "data.json")); got.ID != "data.json" {
		t.Fatalf("absolute = %+v", got)
	}

	// A directory is not a module, and a path through a file is simply missing.
	if _, err := f.Load(nil, "./dir.js"); err == nil || !strings.Contains(err.Error(), "Module not found") {
		t.Fatalf("directory err = %v", err)
	}
	if _, err := f.Load(nil, "./main.js/x.js"); err == nil || !strings.Contains(err.Error(), "Module not found") {
		t.Fatalf("through a file err = %v", err)
	}

	// A known referrer resolves against its own directory; an unknown one by its position under the roots.
	mustLoad(t, f, nil, "./lib/a.js")
	if got := mustLoad(t, f, strPtr("lib/a.js"), "./b.js"); got.ID != "lib/b.js" {
		t.Fatalf("known referrer = %+v", got)
	}
	if got := mustLoad(t, f, strPtr("lib/unseen.js"), "./a"); got.ID != "lib/a.js" {
		t.Fatalf("unknown referrer = %+v", got)
	}
	if got := mustLoad(t, f, strPtr("lib/a.js"), "../main.js"); got.ID != "main.js" {
		t.Fatalf("parent = %+v", got)
	}

	// NUL bytes and file: URLs are refused; escapes are permission errors, not missing files.
	if _, err := f.Load(nil, "./a\x00.js"); err == nil || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("nul err = %v", err)
	}
	if _, err := f.Load(nil, "file:///etc/passwd"); err == nil || !strings.Contains(err.Error(), "file: URLs") {
		t.Fatalf("file url err = %v", err)
	}
	if _, err := f.Load(nil, "../outside.js"); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("escape err = %v", err)
	}

	// Bare specifiers fall through by default.
	for _, spec := range []string{"lib/a.js", "std:fs", "node:url", "url"} {
		if got, err := f.Load(nil, spec); got != nil || err != nil {
			t.Fatalf("bare %q = %+v %v", spec, got, err)
		}
	}
}

func TestFsLoaderRootsAndBareSpecifiers(t *testing.T) {
	dir := realDir(t)
	first := filepath.Join(dir, "first")
	second := filepath.Join(dir, "second")
	putFile(t, filepath.Join(first, "shared.js"), "first")
	putFile(t, filepath.Join(second, "shared.js"), "second")
	putFile(t, filepath.Join(second, "only.js"), "only")
	putFile(t, filepath.Join(second, "lib", "util.js"), "util")
	f, _ := InRoots([]string{first, second})

	// An earlier root shadows a later one; a later root's file is known by its canonical path.
	if got := mustLoad(t, f, nil, "./shared.js"); got.Code != "first" || got.ID != "shared.js" {
		t.Fatalf("shadowed = %+v", got)
	}
	only := mustLoad(t, f, nil, "./only.js")
	if only.Code != "only" || only.ID != filepath.Join(second, "only.js") {
		t.Fatalf("second root = %+v", only)
	}

	// An unknown entry referrer is looked up under each root.
	if got := mustLoad(t, f, strPtr("lib/entry.js"), "./util.js"); got.Code != "util" {
		t.Fatalf("entry under second root = %+v", got)
	}

	// With bare lookup on, bare specifiers search the roots; built-ins and misses still fall through.
	bare := f.WithBareInRoots(true)
	if got := mustLoad(t, bare, nil, "lib/util.js"); got.Code != "util" {
		t.Fatalf("bare = %+v", got)
	}
	if got := mustLoad(t, bare, nil, "lib/util"); got.Code != "util" {
		t.Fatal("bare with extension search")
	}
	for _, spec := range []string{"std:fs", "node:path", "nope/missing.js"} {
		if got, err := bare.Load(nil, spec); got != nil || err != nil {
			t.Fatalf("bare %q = %+v %v", spec, got, err)
		}
	}
}

func TestFsLoaderResolver(t *testing.T) {
	dir := realDir(t)
	root := filepath.Join(dir, "root")
	putFile(t, filepath.Join(root, "lib", "x.js"), "x")
	putFile(t, filepath.Join(root, "lib", "sib.js"), "sib")
	putFile(t, filepath.Join(dir, "outside.js"), "out")
	if err := os.MkdirAll(filepath.Join(root, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	base, _ := InRoot(root)

	// The resolver sees the referrer's path and names candidates relative to its directory.
	var seen []string
	f := base.WithResolver(func(referrer *string, specifier string) (string, bool) {
		ref := "<entry>"
		if referrer != nil {
			ref = *referrer
		}
		seen = append(seen, ref+" "+specifier)
		switch specifier {
		case "@app/x":
			return "lib/x.js", true
		case "@sib":
			return "sib.js", true
		case "@out":
			return filepath.Join(dir, "outside.js"), true
		case "@missing":
			return "lib/none.js", true
		case "@dir":
			return "adir", true
		}
		return "", false
	})
	if got := mustLoad(t, f, nil, "@app/x"); got.ID != "lib/x.js" {
		t.Fatalf("entry resolver = %+v", got)
	}
	if got := mustLoad(t, f, strPtr("lib/x.js"), "@sib"); got.Code != "sib" {
		t.Fatalf("known referrer resolver = %+v", got)
	}
	if got := mustLoad(t, f, strPtr("lib/unknown.js"), "@sib"); got.Code != "sib" {
		t.Fatalf("unknown referrer resolver = %+v", got)
	}
	if seen[0] != "<entry> @app/x" || seen[1] != filepath.Join(root, "lib", "x.js")+" @sib" || seen[2] != filepath.Join(root, "lib", "unknown.js")+" @sib" {
		t.Fatalf("resolver saw %v", seen)
	}

	// Whatever it names is still confined and must be a file.
	if _, err := f.Load(nil, "@out"); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("confined err = %v", err)
	}
	for _, spec := range []string{"@missing", "@dir"} {
		if _, err := f.Load(nil, spec); err == nil || !strings.Contains(err.Error(), "Module not found") {
			t.Fatalf("%s err = %v", spec, err)
		}
	}

	// Declining falls through to the default rules.
	if got := mustLoad(t, f, nil, "./lib/x.js"); got.Code != "x" {
		t.Fatal("default rules after the resolver declines")
	}
	if got, err := f.Load(nil, "bare"); got != nil || err != nil {
		t.Fatal("a declined bare specifier falls through")
	}
}

func TestFsLoaderSymlinks(t *testing.T) {
	dir := realDir(t)
	root := filepath.Join(dir, "root")
	putFile(t, filepath.Join(root, "real.js"), "real")
	putFile(t, filepath.Join(dir, "secret.js"), "secret")
	mustLink(t, filepath.Join(root, "real.js"), filepath.Join(root, "alias.js"))
	mustLink(t, filepath.Join(dir, "secret.js"), filepath.Join(root, "leak.js"))
	f, _ := InRoot(root)

	// A link inside the root loads its target, known by the target's id.
	if got := mustLoad(t, f, nil, "./alias.js"); got.Code != "real" || got.ID != "real.js" {
		t.Fatalf("alias = %+v", got)
	}

	// A link out of the root is refused.
	if _, err := f.Load(nil, "./leak.js"); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("leak err = %v", err)
	}

	// The defensive re-check refuses a canonical path that lands outside.
	if _, err := f.canonicalConfined(root, filepath.Join(root, "leak.js")); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("canonicalConfined err = %v", err)
	}
	if _, err := f.canonicalConfined(root, filepath.Join(root, "gone.js")); err == nil {
		t.Fatal("a missing file has no canonical path")
	}

	// Unrestricted loaders follow links anywhere and name outside files by their path.
	open, _ := NewFsLoader(root, UnrestrictedFs())
	if got := mustLoad(t, open, nil, "./leak.js"); got.Code != "secret" || got.ID != filepath.Join(dir, "secret.js") {
		t.Fatalf("unrestricted leak = %+v", got)
	}
}

func TestFsLoaderCache(t *testing.T) {
	dir := realDir(t)
	a := filepath.Join(dir, "a.js")
	b := filepath.Join(dir, "b.js")
	putFile(t, a, "import './b.js';")
	putFile(t, b, "export const b = 1;")
	f, _ := InRoot(dir)
	compiledA := CompiledModule{Name: "a.js", Code: "A"}

	// The first import reads the file; its compilation answers the next.
	if got := mustLoad(t, f, nil, "./a.js"); got.Kind != LoadedSource {
		t.Fatal("first load reads source")
	}
	if got := mustLoad(t, f, strPtr("a.js"), "./b.js"); got.Kind != LoadedSource {
		t.Fatal("first dep load reads source")
	}
	f.OnCompiled("a.js", compiledA, true)
	f.OnCompiled("b.js", CompiledModule{Code: "B"}, false)
	got := mustLoad(t, f, nil, "./a.js")
	if got.Kind != LoadedCompiled || got.Module.Code != "A" || !got.HasTLA {
		t.Fatalf("cached = %+v", got)
	}
	if f.CacheHits() != 1 || f.CacheMisses() != 2 {
		t.Fatalf("hits=%d misses=%d", f.CacheHits(), f.CacheMisses())
	}

	// Changing a dependency invalidates its importer.
	rewrite(t, b, "export const b = 22;")
	if got := mustLoad(t, f, nil, "./a.js"); got.Kind != LoadedSource {
		t.Fatal("a changed dependency should invalidate the importer")
	}

	// Changing the file itself invalidates it.
	f.OnCompiled("a.js", compiledA, false)
	rewrite(t, a, "import './b.js'; // edited")
	if got := mustLoad(t, f, nil, "./a.js"); got.Kind != LoadedSource || !strings.Contains(got.Code, "edited") {
		t.Fatal("a changed file should be read again")
	}

	// ClearCache forgets compilations.
	f.OnCompiled("a.js", compiledA, false)
	f.ClearCache()
	if got := mustLoad(t, f, nil, "./a.js"); got.Kind != LoadedSource {
		t.Fatal("ClearCache should forget compilations")
	}

	// A compilation for an unknown id, a deleted file, or a changed file is not kept.
	f.OnCompiled("nobody.js", compiledA, false)
	putFile(t, filepath.Join(dir, "gone.js"), "gone")
	mustLoad(t, f, nil, "./gone.js")
	if err := os.Remove(filepath.Join(dir, "gone.js")); err != nil {
		t.Fatal(err)
	}
	f.OnCompiled("gone.js", compiledA, false)
	mustLoad(t, f, nil, "./a.js")
	rewrite(t, a, "import './b.js'; // edited again")
	f.OnCompiled("a.js", compiledA, false)
	if got := mustLoad(t, f, nil, "./a.js"); got.Kind != LoadedSource {
		t.Fatal("a compilation of stale bytes should not be kept")
	}

	// A compilation for a file never read has no entry to fill.
	putFile(t, filepath.Join(dir, "c.js"), "c")
	f.idToPath["c.js"] = filepath.Join(dir, "c.js")
	f.OnCompiled("c.js", compiledA, false)
	if _, ok := f.cache[filepath.Join(dir, "c.js")]; ok {
		t.Fatal("no cache entry should be created")
	}
}

func TestFsLoaderJSONCache(t *testing.T) {
	dir := realDir(t)
	putFile(t, filepath.Join(dir, "d.json"), "{\"k\":1}")
	f, _ := InRoot(dir)

	// A JSON import misses, then its JSON compilation answers with the context marked.
	ctx := &LoadContext{kind: ImportKindJSON}
	if got, err := f.LoadWithContext(nil, "./d.json", ctx); err != nil || got.Kind != LoadedSource || !ctx.kindAware {
		t.Fatalf("json miss = %+v %v", got, err)
	}
	f.OnCompiledWithKind(ImportKindJSON, "d.json", CompiledModule{Code: "json"}, true)
	ctx = &LoadContext{kind: ImportKindJSON}
	got, err := f.LoadWithContext(nil, "./d.json", ctx)
	if err != nil || got.Kind != LoadedCompiled || got.Module.Code != "json" || got.HasTLA || !ctx.cachedJSON {
		t.Fatalf("json hit = %+v %v", got, err)
	}

	// The JS compilation is separate: a JS miss keeps the JSON one, and the JSON hit needs no context.
	if got := mustLoad(t, f, nil, "./d.json"); got.Kind != LoadedSource {
		t.Fatal("a JSON compilation should not answer a JS import")
	}
	f.OnCompiled("d.json", CompiledModule{Code: "js"}, false)
	if got, _ := f.loadForKind(nil, "./d.json", ImportKindJSON, nil); got.Module.Code != "json" {
		t.Fatal("the JSON compilation should survive a JS read")
	}
	if got, _ := f.LoadWithContext(nil, "./d.json", nil); got.Module.Code != "js" {
		t.Fatal("a nil context loads as JavaScript")
	}
}

func TestFsLoaderDepsUnchanged(t *testing.T) {
	dir := realDir(t)
	a := filepath.Join(dir, "a.js")
	b := filepath.Join(dir, "b.js")
	putFile(t, a, "a")
	putFile(t, b, "b")
	f, _ := InRoot(dir)

	// A file without recorded dependencies is unchanged.
	if !f.depsUnchanged(a) {
		t.Fatal("no deps is unchanged")
	}

	// A dependency the cache does not know is a change.
	f.depsOf[a] = map[string]struct{}{b: {}}
	if f.depsUnchanged(a) {
		t.Fatal("an uncached dependency is a change")
	}

	// Matching stamps, even through a cycle, are unchanged.
	infoA, _ := os.Stat(a)
	infoB, _ := os.Stat(b)
	f.cache[a] = &fsCacheEntry{stamp: stampOf(infoA)}
	f.cache[b] = &fsCacheEntry{stamp: stampOf(infoB)}
	f.depsOf[b] = map[string]struct{}{a: {}, b: {}}
	if !f.depsUnchanged(a) {
		t.Fatal("matching stamps are unchanged")
	}

	// A deleted dependency is a change.
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	if f.depsUnchanged(a) {
		t.Fatal("a deleted dependency is a change")
	}
}

func TestFsLoaderReadFailure(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read unreadable files")
	}
	dir := realDir(t)
	locked := filepath.Join(dir, "locked.js")
	putFile(t, locked, "x")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o644) })
	f, _ := InRoot(dir)

	// An unreadable file is an error, not a missing module.
	if _, err := f.Load(nil, "./locked.js"); err == nil || strings.Contains(err.Error(), "Module not found") {
		t.Fatalf("unreadable err = %v", err)
	}
}

func TestLoaderHelpers(t *testing.T) {
	// Known extensions name one path; others try extensions then index files.
	if got := pathCandidates("a.json"); !slices.Equal(got, []string{"a.json"}) {
		t.Fatalf("known = %v", got)
	}
	want := []string{"a", "a.js", "a.mjs", "a.ts", "a/index.js", "a/index.ts"}
	if got := pathCandidates("a"); !slices.Equal(got, want) {
		t.Fatalf("candidates = %v", got)
	}

	// Relative keys resolve lexically, skipping empty and "." segments.
	cases := []struct {
		ref  *string
		spec string
		want string
	}{
		{nil, "./a.js", "a.js"},
		{strPtr("/x//y/z.js"), "./w.js", "x/y/w.js"},
		{strPtr("top.js"), "./sub/./k.js", "sub/k.js"},
		{strPtr("x/y.js"), "..", ""},
	}
	for _, tc := range cases {
		if got, err := resolveRelativeKey(tc.ref, tc.spec); err != nil || got != tc.want {
			t.Fatalf("resolveRelativeKey(%v, %q) = %q %v", tc.ref, tc.spec, got, err)
		}
	}

	// Specifier classification.
	if !isRelativeSpecifier(".") || !isRelativeSpecifier("..") || isRelativeSpecifier(".hidden") {
		t.Fatal("isRelativeSpecifier")
	}
	if isBareSpecifier("./a") || isBareSpecifier("/a") || isBareSpecifier("\\a") || !isBareSpecifier("a/b") {
		t.Fatal("isBareSpecifier")
	}
	if !isMissing(fs.ErrNotExist) || isMissing(fs.ErrPermission) {
		t.Fatal("isMissing")
	}
	if normalizeKey(".\\a\\b") != "a/b" {
		t.Fatal("normalizeKey")
	}
}
