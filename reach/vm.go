package reach

// VM holds all root references outside the object heap.
type VM struct {
	// Stack is the value stack.
	Stack []Slot
	// Frames is the active call frames.
	Frames []Frame
	// Globals is the global variable values.
	Globals []Value
	// Session is the session exports, or nil when there is no session.
	Session *SessionState
	// Live is the values held by live handles.
	Live []Value
	// Lends is the stores lent out, as object ids.
	Lends []Id
	// GlobalMap is the global bindings by name.
	GlobalMap []GlobalEntry
	// GlobalNames is the names of the globals the program declares.
	GlobalNames []Atom
	// ResolvedGlobals is the names the program has resolved to globals.
	ResolvedGlobals []Atom
	// Protos is the compiled function prototypes.
	Protos []Proto
	// Consts is the program's constant values.
	Consts []Value
	// Templates is the program's tagged template sites.
	Templates []TemplateSite
	// Std is the lazily constructed realm prototypes.
	Std StdProtos
	// TemplateObjs is the cached template objects, where an entry is nil until its
	// object is created.
	TemplateObjs []*Id
	// Jobs is the queued promise microtasks.
	Jobs []Job
	// Inbox is the promises waiting in the inbox.
	Inbox []Id
	// Coroutines is the coroutines the VM holds.
	Coroutines []Coroutine
	// Replay is the values queued for replay.
	Replay []Value
	// ConvertReq is the in-flight conversion request, or nil when none.
	ConvertReq *ConvertRequest
	// Reads is the property read cache.
	Reads ReadCache
	// OpenedNext is the iterator opened most recently, or nil when none.
	OpenedNext *OpenedNext
	// Host is the state of the host bridge.
	Host HostState
	// Outcome is the run's final outcome, or nil while it runs.
	Outcome *Outcome
}
