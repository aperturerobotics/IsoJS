package host

// HostFunction is a host-provided function the program may call. Exactly one
// of Sync, Async or Native is its body; a function with none (or with Lost
// set) throws when called.
type HostFunction struct {
	Name   string
	Length uint32
	// OwnName keeps an empty Name as the function's name instead of naming it
	// by where it is.
	OwnName bool

	Sync   SyncBody
	Async  AsyncBody
	Native NativeBody
	// Lost, when set, is the message a call of a function lost on resume throws.
	Lost string

	// Idempotent marks an async function whose calls start again on resume.
	Idempotent bool
	// Thenable makes a synchronous function's object results promise-like.
	Thenable bool
	// Constructible lets the program call it with new.
	Constructible bool
	// TakesFunctions lets host functions from results cross back as themselves.
	TakesFunctions bool
	// Properties are the function's own properties, crossed as values are.
	Properties []HostEntry
	// Snapshot saves the functions in its results across a suspend.
	Snapshot *SnapshotHooks
}

// IsAsync reports whether calls of f run concurrently with the program.
func (f *HostFunction) IsAsync() bool { return f != nil && f.Async != nil }
