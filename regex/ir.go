package regex

// ir.go ports regress's intermediate representation (ir.rs): the tree the
// parser builds and the emitter lowers to instructions.

// nodeKind names what a node matches.
type nodeKind uint8

const (
	// nEmpty matches the empty string.
	nEmpty nodeKind = iota
	// nGoal ends a successful match.
	nGoal
	// nChar matches the code point c.
	nChar
	// nCharSet matches any code point of chars; an empty set always fails.
	nCharSet
	// nCat matches kids in sequence.
	nCat
	// nAlt matches kids[0], else kids[1].
	nAlt
	// nMatchAny matches any code point.
	nMatchAny
	// nMatchAnyExceptLT matches any code point but a line terminator.
	nMatchAnyExceptLT
	// nStartOfLine asserts ^, also after a line terminator when multiline.
	nStartOfLine
	// nEndOfLine asserts $, also before a line terminator when multiline.
	nEndOfLine
	// nWordBoundary asserts \b, or \B when invert.
	nWordBoundary
	// nCapture records kids[0]'s span as capture group group (0-based).
	nCapture
	// nBackRef matches the text of capture group group (1-based).
	nBackRef
	// nBracket matches a code point cps holds, or lacks when invert.
	nBracket
	// nStringSet matches the first of strs that matches, in order.
	nStringSet
	// nLookaround asserts kids[0] matches, ahead or behind, or not when
	// negate; it owns capture groups startGroup up to endGroup.
	nLookaround
	// nLoop repeats kids[0] between min and max times (max < 0 is
	// unbounded), resetting groups startGroup up to endGroup each time.
	nLoop
)

// node is one IR node; the fields a kind does not name stay zero.
type node struct {
	kind  nodeKind
	c     uint32
	chars []uint32
	kids  []*node
	cps   cpSet
	strs  [][]uint32

	multiline    bool
	invert       bool
	unicodeIcase bool
	icase        bool
	negate       bool
	backwards    bool
	greedy       bool

	group      int
	startGroup int
	endGroup   int
	min, max   int
	name       string
	hasName    bool
}

// makeCat joins nodes in sequence: empty, the single node, or a Cat.
func makeCat(nodes []*node) *node {
	switch len(nodes) {
	case 0:
		return &node{kind: nEmpty}
	case 1:
		return nodes[0]
	}
	return &node{kind: nCat, kids: nodes}
}

// makeAlt joins nodes as right-nested alternatives.
func makeAlt(nodes []*node) *node {
	if len(nodes) == 0 {
		return &node{kind: nEmpty}
	}
	right := nodes[len(nodes)-1]
	for i := len(nodes) - 2; i >= 0; i-- {
		right = &node{kind: nAlt, kids: []*node{nodes[i], right}}
	}
	return right
}

// reverseLookbehindCats reverses every Cat inside a lookbehind, walking
// preorder as regress's finalize does, so a lookbehind body matches right
// to left. Strings of a StringSet keep their order.
func reverseLookbehindCats(n *node, inLookbehind bool) {
	switch n.kind {
	case nCat:
		if inLookbehind {
			for i, j := 0, len(n.kids)-1; i < j; i, j = i+1, j-1 {
				n.kids[i], n.kids[j] = n.kids[j], n.kids[i]
			}
		}
		for _, k := range n.kids {
			reverseLookbehindCats(k, inLookbehind)
		}
	case nAlt, nCapture, nLoop:
		for _, k := range n.kids {
			reverseLookbehindCats(k, inLookbehind)
		}
	case nLookaround:
		reverseLookbehindCats(n.kids[0], n.backwards)
	}
}
