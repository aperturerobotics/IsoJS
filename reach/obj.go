package reach

// Obj represents a heap object whose outgoing references are traced by Head, Bulk, and Children.
type Obj struct {
	Proto *Id
	Props []Prop
	Kind  ObjKind

	// Bulk storage fields used by Array, Arguments, ListIter, Map, Set, WeakMap, WeakSet.
	Items    []Value
	MapSlots []MapSlot

	// Head fields for specialized object kinds.
	StrIterStr    StrId
	BytesStore    Id
	HostItems     [3]Value
	Namespace     NamespaceData
	Closure       ClosureData
	NativeName    Atom
	NativeData    Value
	Bound         BoundData
	Promise       PromiseData
	Generator     GenState
	IterTarget    Id
	ResolversProm Id
	CrossValues   []Value
	Combinator    CombinatorData
	IterHelper    IterHelperData
	URLParams     Id
	SearchURL     *Id
	AsyncGen      AsyncGenData
	AccessorGet   Value
	AccessorSet   Value
	AsyncSyncId   Id
	AsyncSyncNext Value
}
