package run

// Running is a started run: its VM, its source, and the entry body to call.
type Running struct {
	// VM is the machine that runs the program.
	VM *VM
	// Code is the program text.
	Code string
	// Entry is the index of the function the run calls.
	Entry int
	// TypeScript is true when the source is TypeScript.
	TypeScript bool
	runHook    RunHook
}

// NewRunning returns a run of vm's loaded program (its entry is the one Load recorded).
func NewRunning(vm *VM, code string, typescript bool) *Running {
	return NewRunningWithEntry(vm, code, vm.Entry, typescript)
}

// Run drives the run to its end: through the runtime's RunHook when it has one, otherwise by calling the
// program's entry and copying out its outcome.
func (r *Running) Run() (Outcome, error) {
	if r.runHook != nil {
		return r.runHook(r)
	}
	CallMain(r.VM, r.Entry)
	return Finish(r), nil
}
