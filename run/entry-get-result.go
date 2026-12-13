package run

// EntryGetResult holds either an immediately read entry property value or a Flow requesting a getter call.
type EntryGetResult struct {
	Val     Value
	Flow    *Flow
	Pending bool
}
