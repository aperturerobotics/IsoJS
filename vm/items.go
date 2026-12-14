package vm

// AppendItems appends vals to an array's items, doubling the capacity when it
// runs out. append alone grows a large slice by about 1.25x, so building an
// array by push allocated about five times its final size; doubling holds the
// total to about twice.
func AppendItems(items []Value, vals ...Value) []Value {
	if len(items)+len(vals) > cap(items) {
		items = growItems(items, len(vals))
	}
	return append(items, vals...)
}

// growItems copies items into a slice with room for extra more, at least
// double the old capacity.
//
//go:noinline
func growItems(items []Value, extra int) []Value {
	grown := make([]Value, len(items), max(len(items)+extra, 2*cap(items), 4))
	copy(grown, items)
	return grown
}
