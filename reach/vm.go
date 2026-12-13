package reach

// VM holds all root references outside the object heap.
type VM struct {
	Stack           []Slot
	Frames          []Frame
	Globals         []Value
	Session         *SessionState
	Live            []Value
	Lends           []Id
	GlobalMap       []GlobalEntry
	GlobalNames     []Atom
	ResolvedGlobals []Atom
	Protos          []Proto
	Consts          []Value
	Templates       []TemplateSite
	Std             StdProtos
	TemplateObjs    []*Id
	Jobs            []Job
	Inbox           []Id
	Coroutines      []Coroutine
	Replay          []Value
	ConvertReq      *ConvertRequest
	Reads           ReadCache
	OpenedNext      *OpenedNext
	Host            HostState
	Outcome         *Outcome
}
