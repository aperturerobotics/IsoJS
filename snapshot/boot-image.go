package snapshot

// BootImage holds the cached VM state produced by running a runtime's boot modules once.
// Each subsequent run clones from BootImage so boot module interpretation is paid only once.
type BootImage struct {
	Atoms         *Strings
	HeapObjs      []Obj
	HeapWeak      bool
	Cells         []Slot
	Realm         Realm
	Names         Names
	GlobalMap     map[Atom]Value
	CharStrs      []StrID
	Protos        []*FuncProto
	Consts        []Value
	Templates     []TemplateSite
	TemplateObjs  []*ID
	Globals       []Value
	GlobalNames   []Atom
	LoadedSources []*ModuleSource
	BigInts       BigIntIntern
	ArraysWalked  bool
	Digest        string
}

// NewVM clones this BootImage into an independent VM ready to run user code.
func (img *BootImage) NewVM(host *RunHost, limits Limits) *VM {
	// Deep-clone mutable tables while sharing immutable prototypes and module sources.
	if host == nil {
		host = BareRunHost()
	}
	host.BootImage = img
	host.BootDigest = img.Digest
	globalMap := make(map[Atom]Value, len(img.GlobalMap))
	for k, v := range img.GlobalMap {
		globalMap[k] = v
	}

	// Assemble the cloned VM and capture its snapshot base.
	var loadedCode *LoadedCodeState
	if len(img.LoadedSources) > 0 {
		loadedCode = &LoadedCodeState{
			Sources: append([]*ModuleSource(nil), img.LoadedSources...),
		}
	}
	vm := &VM{
		Host:         host,
		Limits:       limits,
		Atoms:        img.Atoms.Clone(),
		Heap:         FromBootHeap(img.HeapObjs, img.HeapWeak),
		Cells:        append([]Slot(nil), img.Cells...),
		Realm:        img.Realm,
		Names:        img.Names,
		GlobalMap:    globalMap,
		CharStrs:     append([]StrID(nil), img.CharStrs...),
		Protos:       append([]*FuncProto(nil), img.Protos...),
		NativeProto:  &FuncProto{Meta: &ProtoMeta{Name: "<native>"}},
		Consts:       append([]Value(nil), img.Consts...),
		Templates:    append([]TemplateSite(nil), img.Templates...),
		TemplateObjs: append([]*ID(nil), img.TemplateObjs...),
		Globals:      append([]Value(nil), img.Globals...),
		GlobalNames:  append([]Atom(nil), img.GlobalNames...),
		LoadedCode:   loadedCode,
		BigInts:      img.BigInts.Clone(),
		ArraysWalked: img.ArraysWalked,
		NativeList:   defaultNatives(),
		RNG:          1,
	}
	vm.SnapshotBase = BaseOf(vm)
	return vm
}
