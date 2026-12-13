package reach

// OpenedNext holds an active iterator object and its next method.
type OpenedNext struct {
	// Iter is the iterator that was opened.
	Iter Id
	// Next is the next method read from the iterator.
	Next Value
}
