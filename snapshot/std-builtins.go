package snapshot

// StdBuiltins tracks lazy standard built-in initialization flags.
type StdBuiltins struct {
	// RegExp reports that RegExp is installed.
	RegExp bool
	// Date reports that Date is installed.
	Date bool
	// Uint8 reports that Uint8Array is installed.
	Uint8 bool
	// Buffer reports that Buffer is installed.
	Buffer bool
	// TextEncoder reports that TextEncoder is installed.
	TextEncoder bool
	// TextDecoder reports that TextDecoder is installed.
	TextDecoder bool
	// WeakMap reports that WeakMap is installed.
	WeakMap bool
	// WeakSet reports that WeakSet is installed.
	WeakSet bool
	// IteratorHelper reports that the iterator helpers are installed.
	IteratorHelper bool
	// URIError reports that URIError is installed.
	URIError bool
	// URL reports that URL is installed.
	URL bool
	// Params reports that URLSearchParams is installed.
	Params bool
	// Headers reports that Headers is installed.
	Headers bool
	// Loaded reports that dynamically loaded code support is installed.
	Loaded bool
	// ArrayBuffer reports that ArrayBuffer is installed.
	ArrayBuffer bool
	// Typed reports that the typed array classes are installed.
	Typed bool
	// BigInt reports that BigInt is installed.
	BigInt bool
	// DataView reports that DataView is installed.
	DataView bool
	// Crypto reports that crypto is installed.
	Crypto bool
}
