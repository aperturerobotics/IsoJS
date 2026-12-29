// Package host provides built-in global names and thin host-boundary helpers
// wired directly onto isojs/engine, isojs/vm, and isojs/hostfunc.
package host

import (
	"context"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/vm"
)

// GlobalNames are the built-in global names bound in every program before its
// host globals, in binding order.
var GlobalNames = []string{
	"require", "undefined", "NaN", "Infinity", "Object", "Function", "Array", "Math", "JSON", "console",
	"Promise", "Symbol", "Iterator", "Number", "BigInt", "String", "Boolean", "parseInt", "parseFloat",
	"isFinite", "isNaN", "Date", "RegExp", "Map", "Set", "WeakMap", "WeakSet", "WeakRef",
	"FinalizationRegistry", "URL", "URLSearchParams", "Headers", "ArrayBuffer", "DataView", "Uint8Array", "Buffer",
	// The typed arrays besides Uint8Array.
	"Uint16Array", "Uint32Array", "Int32Array", "Float32Array", "Float64Array", "Int8Array",
	"Uint8ClampedArray", "Int16Array", "Float16Array", "BigInt64Array", "BigUint64Array",
	"TextEncoder", "TextDecoder", "encodeURI", "encodeURIComponent", "decodeURI", "decodeURIComponent",
	"atob", "btoa", "crypto", "structuredClone", "Error", "TypeError", "RangeError", "SyntaxError",
	"ReferenceError", "EvalError", "URIError", "AggregateError",
}

// ImportGlobal is the hidden global the compiler loads modules through. It is
// not an identifier, so programs cannot name it.
const ImportGlobal = "%import"

// InterruptedMessage is the message of a run a host call interrupted.
const InterruptedMessage = "The run was interrupted."

// Boundary is the host-capability boundary attached to a vm.Vm.
type Boundary = engine.HostBoundary

// Launcher creates a hostfunc.Task for an asynchronous host function call.
type Launcher = engine.Launcher

// NewBoundary attaches a host capability boundary to v under ctx. A nil ctx
// defaults to context.Background and a nil launch defaults to engine.LaunchGo.
func NewBoundary(ctx context.Context, v *vm.Vm, launch Launcher) *Boundary {
	if ctx == nil {
		ctx = context.Background()
	}
	if launch == nil {
		launch = engine.LaunchGo
	}
	return engine.NewHostBoundary(ctx, v, launch)
}

// Install crosses hv into the VM attached to b and binds it as global name.
func Install(b *Boundary, name string, hv hostfunc.HostValue) error {
	return b.Install(name, hv)
}
