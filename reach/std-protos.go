package reach

// StdProtos holds lazily constructed built-in realm prototypes.
type StdProtos struct {
	// RegExp is the prototype of regular expressions.
	RegExp Id
	// Date is the prototype of dates.
	Date Id
	// Uint8 is the prototype of Uint8Array.
	Uint8 Id
	// Buffer is the prototype of buffers.
	Buffer Id
	// TextEncoder is the prototype of text encoders.
	TextEncoder Id
	// TextDecoder is the prototype of text decoders.
	TextDecoder Id
	// WeakMap is the prototype of weak maps.
	WeakMap Id
	// WeakSet is the prototype of weak sets.
	WeakSet Id
	// IteratorHelper is the prototype of iterator helpers.
	IteratorHelper Id
	// URIError is the prototype of URIError.
	URIError Id
	// URL is the prototype of URLs.
	URL Id
	// Params is the prototype of URL search params.
	Params Id
	// Headers is the prototype of headers.
	Headers Id
	// ArrayBuffer is the prototype of array buffers.
	ArrayBuffer Id
	// DataView is the prototype of data views.
	DataView Id
	// BigInt is the prototype of BigInt wrapper objects.
	BigInt Id
	// Crypto is the prototype of the crypto object.
	Crypto Id
	// Typed is the prototypes of the typed array kinds.
	Typed []Id
}
