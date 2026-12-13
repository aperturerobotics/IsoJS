package reach

// StdProtos holds lazily constructed built-in realm prototypes.
type StdProtos struct {
	RegExp         Id
	Date           Id
	Uint8          Id
	Buffer         Id
	TextEncoder    Id
	TextDecoder    Id
	WeakMap        Id
	WeakSet        Id
	IteratorHelper Id
	URIError       Id
	URL            Id
	Params         Id
	Headers        Id
	ArrayBuffer    Id
	DataView       Id
	BigInt         Id
	Crypto         Id
	Typed          []Id
}
