package strbuiltin

// Regex is a compiled ECMAScript regular expression.
type Regex struct {
	root       node
	numGroups  int
	namedOrder []string
	namedMap   map[string][]int
	ignoreCase bool
	multiline  bool
	dotAll     bool
	unicode    bool
	sticky     bool
}

// FindFrom returns the leftmost match starting at or after UTF-16 offset start.
func (re *Regex) FindFrom(units []uint16, start int) *Match {
	// Reject a start outside the text, then try each start position up to the
	// limit, which is start itself for a sticky regex.
	if start < 0 || start > len(units) {
		return nil
	}
	limit := len(units)
	if re.sticky {
		limit = start
	}
	for pos := start; pos <= limit; pos++ {
		ctx := &matchCtx{
			re:      re,
			units:   units,
			caps:    make([]Range, re.numGroups+1),
			maxStep: 1_000_000,
		}
		end, ok := ctx.exec(&re.root, pos, func(endPos int) (int, bool) {
			return endPos, true
		})
		if ok {
			ctx.caps[0] = Range{Start: pos, End: end, Valid: true}
			return &Match{
				Groups:     ctx.caps,
				NamedOrder: re.namedOrder,
				NamedMap:   re.namedMap,
			}
		}
		if re.sticky {
			break
		}
	}
	return nil
}
