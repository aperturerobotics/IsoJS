// Package modules implements ES module support for IsoJS programs: loaders that find modules in memory or
// on disk, static discovery of a program's module graph with transitive top-level await, JSON modules, and the
// module system that compiles entries and answers imports at run time.
package modules

// ImportKind is how a module is imported: as JavaScript (or TypeScript), or as JSON through an import attribute.
type ImportKind uint8

const (
	// ImportKindJS is an ordinary import of a JavaScript or TypeScript module.
	ImportKindJS ImportKind = iota
	// ImportKindJSON is an import with { type: "json" }, whose module is the parsed JSON value.
	ImportKindJSON
)

// String returns the label the module runtime uses for the kind.
func (k ImportKind) String() string {
	if k == ImportKindJSON {
		return importKindLabelJSON
	}
	return importKindLabelJS
}

// ModuleKey names a compiled module by id and the kind it was compiled as.
type ModuleKey struct {
	// ID is the module's id.
	ID string
	// Kind is the kind the module was imported as.
	Kind ImportKind
}

// less orders keys by id, then JavaScript before JSON.
func (k ModuleKey) less(other ModuleKey) bool {
	if k.ID != other.ID {
		return k.ID < other.ID
	}
	return k.Kind < other.Kind
}

// LoadedModuleKind classifies what a ModuleLoader returned for an import.
type LoadedModuleKind uint8

const (
	// LoadedSource is module source text still to be compiled.
	LoadedSource LoadedModuleKind = iota
	// LoadedCompiled is a module already compiled, by the embedder or a loader's cache.
	LoadedCompiled
	// LoadedValue is a value the host holds, imported as it is.
	LoadedValue
)

// ModuleErrorKind classifies why preparing modules failed.
type ModuleErrorKind uint8

const (
	// ModuleErrorLoad is a loader that refused or could not find an import.
	ModuleErrorLoad ModuleErrorKind = iota
	// ModuleErrorParse is source that is not a valid module.
	ModuleErrorParse
	// ModuleErrorCompile is source over the source limit, or lowered source the runtime refused to compile.
	ModuleErrorCompile
	// ModuleErrorInternal is a failure of the module system itself.
	ModuleErrorInternal
)

// ModuleLoader resolves and loads modules for a program's imports.
//
// Load returns nil without an error for a specifier the loader does not hold, which the host's own require
// then answers. A loader may cache what modules compiled to through OnCompiled and hand them back later.
type ModuleLoader interface {
	// Load resolves specifier imported from referrer (nil for the entry) and loads it.
	Load(referrer *string, specifier string) (*LoadedModule, error)
	// OnCompiled tells the loader what a JavaScript module it handed out as source compiled to.
	OnCompiled(id string, module CompiledModule, hasTLA bool)
}

// ContextLoader is a ModuleLoader that also sees how each import is made, so it can answer JSON imports and
// cache their compilations apart from JavaScript ones.
type ContextLoader interface {
	ModuleLoader
	// LoadWithContext loads specifier for the import kind ctx carries, marking ctx as it answers.
	LoadWithContext(referrer *string, specifier string, ctx *LoadContext) (*LoadedModule, error)
}

// KindAwareCompiled is a ModuleLoader told of compilations together with the kind they were compiled as.
type KindAwareCompiled interface {
	// OnCompiledWithKind tells the loader what a module it handed out as source compiled to as kind.
	OnCompiledWithKind(kind ImportKind, id string, module CompiledModule, hasTLA bool)
}

// cacheClearer is a loader whose compilation cache can be cleared.
type cacheClearer interface {
	// ClearCache clears the compilation cache.
	ClearCache()
}

// loadOutcome is a loader's answer to one import and what it recorded on the import's context.
type loadOutcome struct {
	loaded     *LoadedModule
	err        error
	cachedJSON bool
	kindAware  bool
}

// loadWithKind loads specifier as kind. A loader that does not see import kinds loads it as JavaScript; a nil
// loader holds nothing.
func loadWithKind(loader ModuleLoader, referrer *string, specifier string, kind ImportKind) loadOutcome {
	// Return an empty outcome for a nil loader, then load through the
	// context-aware method when the loader has one.
	if loader == nil {
		return loadOutcome{}
	}
	ctx := &LoadContext{kind: kind}
	var loaded *LoadedModule
	var err error
	if aware, ok := loader.(ContextLoader); ok {
		loaded, err = aware.LoadWithContext(referrer, specifier, ctx)
	} else {
		loaded, err = loader.Load(referrer, specifier)
	}
	return loadOutcome{loaded: loaded, err: err, cachedJSON: ctx.cachedJSON, kindAware: ctx.kindAware}
}

// onCompiledWithKind tells loader what a module compiled to as kind. A loader that does not see import kinds is
// only told of JavaScript compilations.
func onCompiledWithKind(loader ModuleLoader, kind ImportKind, id string, module CompiledModule, hasTLA bool) {
	if loader == nil {
		return
	}
	if aware, ok := loader.(KindAwareCompiled); ok {
		aware.OnCompiledWithKind(kind, id, module, hasTLA)
		return
	}
	if kind == ImportKindJS {
		loader.OnCompiled(id, module, hasTLA)
	}
}
