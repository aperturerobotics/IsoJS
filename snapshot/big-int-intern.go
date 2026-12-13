package snapshot

// BigIntIntern holds interned BigInt values as canonical hex strings.
type BigIntIntern struct {
	// Values holds the decimal text of each interned BigInt, indexed by its constant id.
	Values []string
}

// Clone returns a copy of BigIntIntern.
func (b BigIntIntern) Clone() BigIntIntern {
	return BigIntIntern{Values: append([]string(nil), b.Values...)}
}
