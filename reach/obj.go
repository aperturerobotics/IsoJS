package reach

// Obj represents a heap object whose outgoing references are traced by Head, Bulk, and Children.
type Obj struct {
	// Proto is the object's prototype, or nil when it has none.
	Proto *Id
	// Props is the object's own properties in order.
	Props []Prop
	// Kind selects which of the kind-specific fields the object holds.
	Kind ObjKind

	// Items is the elements of an array, arguments object or list iterator.
	Items []Value
	// MapSlots is the table of a Map, Set, WeakMap or WeakSet.
	MapSlots []MapSlot

	// StrIterStr is the string a string iterator walks.
	StrIterStr StrId
	// BytesStore is the store a byte buffer reads and writes.
	BytesStore Id
	// HostItems is the get, set and delete hooks of a host items object.
	HostItems [3]Value
	// Namespace is the identity of a namespace object.
	Namespace NamespaceData
	// Closure is the captured state of a closure.
	Closure ClosureData
	// NativeName is the name of a native function.
	NativeName Atom
	// NativeData is the value a native function carries.
	NativeData Value
	// Bound is the target, receiver and arguments of a bound function.
	Bound BoundData
	// Promise is the state and reactions of a promise.
	Promise PromiseData
	// Generator is the execution state of a generator.
	Generator GenState
	// IterTarget is the object an array, map or exotic iterator walks.
	IterTarget Id
	// ResolversProm is the promise a resolvers object settles.
	ResolversProm Id
	// CrossValues is the values a crossing walk holds.
	CrossValues []Value
	// Combinator is the state of a promise combinator.
	Combinator CombinatorData
	// IterHelper is the state of an iterator helper.
	IterHelper IterHelperData
	// URLParams is the search params object of a URL.
	URLParams Id
	// SearchURL is the URL a search params object belongs to, or nil when none.
	SearchURL *Id
	// AsyncGen is the state and request queue of an async generator.
	AsyncGen AsyncGenData
	// AccessorGet is the getter of an accessor pair.
	AccessorGet Value
	// AccessorSet is the setter of an accessor pair.
	AccessorSet Value
	// AsyncSyncId is the synchronous iterator an async-from-sync iterator wraps.
	AsyncSyncId Id
	// AsyncSyncNext is the next method of the wrapped synchronous iterator.
	AsyncSyncNext Value
}
