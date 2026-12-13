package collector

// PausedStrFree holds temporarily suspended string free-list state so builtin
// initialization can append fresh strings at the end of the arena.
type PausedStrFree struct {
	free []StrId
	trim *auxTrim
}
