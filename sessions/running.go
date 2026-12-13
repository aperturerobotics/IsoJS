package sessions

// Running represents an in-flight VM execution that can be offloaded to a Worker.
type Running struct {
	// VM is the VM the run executes on.
	VM *VM
}
