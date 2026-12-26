package snapshot

import "maps"

// BootImage holds the cached VM state produced by running a runtime's boot modules once.
// Each subsequent run clones from BootImage so boot module interpretation is paid only once.
type BootImage struct {
	// Atoms is the string table at the end of boot.
	Atoms *Strings
	// HeapObjs are the heap objects created by boot.
	HeapObjs []Obj
	// HeapWeak records whether the boot heap tracks weak references.
	HeapWeak bool
	// Cells are the variable cells created by boot.
	Cells []Slot
	// Realm holds the intrinsic prototype ids.
	Realm Realm
	// Names holds the pre-interned well known property atoms.
	Names Names
	// GlobalMap maps global names to their values.
	GlobalMap map[Atom]Value
	// CharStrs caches the single character strings by code unit.
	CharStrs []StrID
	// Protos are the function prototypes compiled during boot.
	Protos []*FuncProto
	// Consts is the constant pool built during boot.
	Consts []Value
	// Templates are the template literal sites registered during boot.
	Templates []TemplateSite
	// TemplateObjs caches the template objects created for Templates.
	TemplateObjs []*ID
	// Globals holds global variable slots in declaration order.
	Globals []Value
	// GlobalNames holds the atom for each entry of Globals.
	GlobalNames []Atom
	// LoadedSources are the module sources loaded during boot.
	LoadedSources []*ModuleSource
	// BigInts is the BigInt intern table.
	BigInts BigIntIntern
	// ArraysWalked records that existing arrays were already converted to the dense form.
	ArraysWalked bool
	// Digest identifies this image; a restore must match it.
	Digest string
}

// NewVM clones this BootImage into an independent VM ready to run user code.
func (img *BootImage) NewVM(host *RunHost, limits Limits) *VM {
	// Deep-clone mutable tables while sharing immutable prototypes and module sources.
	if host == nil {
		host = BareRunHost()
	}
	host.BootImage = img
	host.BootDigest = img.Digest
	var globalMap map[Atom]Value
	if len(img.GlobalMap) > 0 {
		globalMap = maps.Clone(img.GlobalMap)
	} else {
		globalMap = make(map[Atom]Value)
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
