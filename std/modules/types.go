// Package modules implements ES module support for IsoJS programs: loaders that find modules in memory or
// on disk, static discovery of a program's module graph with transitive top-level await, JSON modules, and the
// module system that compiles entries and answers imports at run time.
package modules

import (
	"fmt"
)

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
	ID   string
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

// LoadedModule is what a loader found for one import.
type LoadedModule struct {
	Kind LoadedModuleKind
	// ID is the module's identity: equal ids are one module, and the id is the referrer of its own imports.
	ID string

	// Code and TypeScript describe a LoadedSource.
	Code       string
	TypeScript bool

	// Module and HasTLA describe a LoadedCompiled.
	Module CompiledModule
	HasTLA bool

	// Value is a LoadedValue's value.
	Value HostValue
}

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

// ModuleError describes a failure to load, parse or compile a module.
type ModuleError struct {
	Kind ModuleErrorKind
	// Name is the module a parse or compile error is in.
	Name string
	// Referrer is the module whose import failed to load; nil for the entry.
	Referrer *string
	// Specifier is the import that failed to load.
	Specifier string
	// Message describes a load or internal failure, or a parse error's reason.
	Message string
	// Diag is a parse or compile error's diagnostic.
	Diag *Diagnostic
}

// Error describes the failure.
func (e *ModuleError) Error() string {
	switch e.Kind {
	case ModuleErrorLoad:
		if e.Referrer != nil {
			return fmt.Sprintf("Cannot load module %q from %q: %s", e.Specifier, *e.Referrer, e.Message)
		}
		return fmt.Sprintf("Cannot load module %q: %s", e.Specifier, e.Message)
	case ModuleErrorParse, ModuleErrorCompile:
		if e.Diag != nil {
			return e.Diag.Message
		}
		return fmt.Sprintf("module error in %q: %s", e.Name, e.Message)
	default:
		return e.Message
	}
}

// Diagnostic returns a parse or compile error's diagnostic, or nil for other errors.
func (e *ModuleError) Diagnostic() *Diagnostic {
	return e.Diag
}

// IntoDiagnostic returns the error as a diagnostic: its own for a parse or compile error, and an execution
// failure carrying its message otherwise.
func (e *ModuleError) IntoDiagnostic() Diagnostic {
	if e.Diag != nil {
		return *e.Diag
	}
	return Diagnostic{Kind: DiagnosticExecutionFailure, Message: e.Error()}
}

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
	ClearCache()
}

// LoadContext describes one import to a ContextLoader and records how the loader answered it.
type LoadContext struct {
	kind       ImportKind
	kindAware  bool
	cachedJSON bool
}

// Kind returns how the module is imported.
func (c *LoadContext) Kind() ImportKind {
	return c.kind
}

// MarkKindAware records that the loader answered for the import's kind, so it is told of JSON compilations.
func (c *LoadContext) MarkKindAware() {
	c.kindAware = true
}

// MarkCachedJSON records that a compiled module handed out for a JSON import is the loader's cached JSON
// compilation, not a module the embedder compiled.
func (c *LoadContext) MarkCachedJSON() {
	c.cachedJSON = true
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
