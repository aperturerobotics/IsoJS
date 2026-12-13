package snapshot

// StdBuiltins tracks lazy standard built-in initialization flags.
type StdBuiltins struct {
	RegExp         bool
	Date           bool
	Uint8          bool
	Buffer         bool
	TextEncoder    bool
	TextDecoder    bool
	WeakMap        bool
	WeakSet        bool
	IteratorHelper bool
	URIError       bool
	URL            bool
	Params         bool
	Headers        bool
	Loaded         bool
	ArrayBuffer    bool
	Typed          bool
	BigInt         bool
	DataView       bool
	Crypto         bool
}
