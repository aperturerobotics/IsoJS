package reach

// IterHelperData holds references for an iterator helper object.
type IterHelperData struct {
	// Iter is the iterator the helper reads from.
	Iter Value
	// Next is the next method of Iter.
	Next Value
	// Site is a value the helper holds alongside its iterator.
	Site Value
	// Op is the operation the helper applies.
	Op HelperOpKind
	// Fn is the callback of a map, filter or flatMap helper.
	Fn Value
	// HasInner is set while a flatMap helper is iterating an inner iterator.
	HasInner bool
	// InnerA is the inner iterator of a flatMap helper.
	InnerA Value
	// InnerB is the next method of the inner iterator.
	InnerB Value
}
