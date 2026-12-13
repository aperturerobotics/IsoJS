package run

// EntryReadResult holds either an immediately read (key, value) pair or a Flow requesting a getter call.
type EntryReadResult struct {
	Key     Value
	Val     Value
	Flow    *Flow
	Pending bool
}
