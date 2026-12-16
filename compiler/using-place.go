package compiler

// usingPlace is where a statement stands, for a using declaration there.
type usingPlace uint8

const (
	// usingFree is a block or function body, where using may stand.
	usingFree usingPlace = iota
	// usingScriptTop is the program's top level, which oxc's semantic
	// pass refuses using at.
	usingScriptTop
	// usingNested is a bare case clause or a label's body, which oxc's
	// parser refuses using in.
	usingNested
)

// usingRefused is psychoscript's message for a using declaration where
// one may not stand.
const usingRefused = "Using declaration cannot appear in the top level when source type is `script` or in the bare case statement"
