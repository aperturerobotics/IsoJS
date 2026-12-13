package reach

// IterHelperData holds references for an iterator helper object.
type IterHelperData struct {
	Iter     Value
	Next     Value
	Site     Value
	Op       HelperOpKind
	Fn       Value
	HasInner bool
	InnerA   Value
	InnerB   Value
}
