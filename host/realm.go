package host

// Realm holds a VM's intrinsic objects.
type Realm struct {
	Global        ID
	ObjectProto   ID
	FunctionProto ID
	ArrayProto    ID
	PromiseProto  ID
	ErrorProto    ID
	// ErrorProtos maps a native error name ("TypeError") to its prototype.
	ErrorProtos map[string]ID
}
