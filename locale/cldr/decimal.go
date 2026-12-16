package cldr

import "github.com/aperturerobotics/isojs/internal/table"

// DecimalSymbols are a locale's decimal formatting symbols in one numbering
// system, ICU4X's DecimalSymbols: the strings around a signed number, the
// separators, the numbering system the entry is for, and the grouping sizes.
type DecimalSymbols struct {
	// MinusPrefix precedes a negative number.
	MinusPrefix string
	// MinusSuffix follows a negative number.
	MinusSuffix string
	// PlusPrefix precedes a number shown with a plus sign.
	PlusPrefix string
	// PlusSuffix follows a number shown with a plus sign.
	PlusSuffix string
	// Decimal separates the integer and fraction digits.
	Decimal string
	// Group separates groups of integer digits.
	Group string
	// System is the numbering system the symbols are for, whose digits a
	// formatter uses unless another system with digits was asked for.
	System string
	// Primary is the size of the group next to the decimal separator, zero
	// for no grouping.
	Primary uint8
	// Secondary is the size of the groups further left, zero for Primary's.
	Secondary uint8
	// MinGrouping is the fewest digits left of the first separator for the
	// auto strategy to group.
	MinGrouping uint8
}

// Decimal returns the symbols and digits ICU4X's DecimalFormatter formats l
// with when nu names a numbering system (empty for the locale's own): the
// first entry for nu along l's fallback chain, else the first entry for the
// locale's own system along it, and nu's digits, else the digits of the
// symbols' system.
func Decimal(l Locale, nu string) (DecimalSymbols, [10]rune) {
	// Look the symbols up for nu along the chain, then for the default system.
	idx, found := uint8(0), false
	if nu != "" {
		idx, found = decimalLookup(l, nu)
	}
	if !found {
		idx, _ = decimalLookup(l, "")
	}
	sym := decimalSymbols[idx]

	// Take nu's digits when it has them, else the symbols' system's.
	digits, ok := table.Find(decimalDigits, nu)
	if !ok {
		digits = table.Get(decimalDigits, sym.System)
	}
	return sym, digits
}

// decimalLookup returns the decimal symbols entry for the numbering system
// attr (empty for the locale's own) at the first locale of l's fallback chain
// that has one.
func decimalLookup(l Locale, attr string) (uint8, bool) {
	idx, found := uint8(0), false
	Fallback(l, func(c Locale) bool {
		idx, found = table.Find(decimalSymbolsIndex, attr+"/"+c.String())
		return !found
	})
	return idx, found
}
