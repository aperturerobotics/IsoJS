package modules

import (
	"strconv"
)

// ModuleError describes a failure to load, parse or compile a module.
type ModuleError struct {
	// Kind is the class of the failure.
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
			return "Cannot load module " + strconv.Quote(e.Specifier) + " from " + strconv.Quote(*e.Referrer) + ": " + e.Message
		}
		return "Cannot load module " + strconv.Quote(e.Specifier) + ": " + e.Message
	case ModuleErrorParse, ModuleErrorCompile:
		if e.Diag != nil {
			return e.Diag.Message
		}
		return "module error in " + strconv.Quote(e.Name) + ": " + e.Message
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
