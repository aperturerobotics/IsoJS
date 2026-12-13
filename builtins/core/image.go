package core

import "sync"

// Image captures the initialized fresh runtime built once per process by Setup.
// Individual runs clone this image rather than rebuilding core prototypes and globals.
type Image struct {
	// Atoms is the interned string table after Setup.
	Atoms Strings
	// Heap holds the prototype and global objects Setup allocated.
	Heap Heap
	// Realm holds the prototype IDs Setup created.
	Realm Realm
	// Names holds the cached property name atoms.
	Names Names
	// GlobalMap maps global name atoms to their values.
	GlobalMap map[Atom]Value
	// CharStrs caches the single character strings by code unit.
	CharStrs []StrID
}

// Seeds reports whether atoms started from this image's interned string table.
func (img *Image) Seeds(atoms *Strings) bool {
	// Verify that atoms has at least as many buffers and entries, and matches anchor atoms.
	bufs, count := img.Atoms.Counts()
	haveBufs, haveCount := atoms.Counts()
	if haveBufs < bufs || haveCount < count {
		return false
	}
	lenAtom, okLen := atoms.Lookup("length")
	bufAtom, okBuf := atoms.Lookup("buffer")
	return okLen && okBuf && lenAtom == img.Names.Length && bufAtom == img.Names.Buffer
}

var cachedImage = sync.OnceValue(func() *Image {
	// Build a fresh scratch VM once and snapshot its initialized runtime state.
	vm := NewScratchVM()
	vm.Setup()
	return &Image{
		Atoms:     vm.Atoms,
		Heap:      vm.Heap,
		Realm:     vm.Realm,
		Names:     vm.Names,
		GlobalMap: vm.GlobalMap,
		CharStrs:  vm.CharStrs,
	}
})

// CachedImage returns the process-wide prebuilt runtime Image.
func CachedImage() *Image {
	return cachedImage()
}

// NewVMFromImage creates a new VM initialized by cloning img.
func NewVMFromImage(img *Image) *VM {
	// Deep-copy mutable maps, slices, strings, and heap so runs remain isolated.
	globalMap := make(map[Atom]Value, len(img.GlobalMap))
	for k, v := range img.GlobalMap {
		globalMap[k] = v
	}
	charStrs := append([]StrID(nil), img.CharStrs...)
	return &VM{
		Atoms:     img.Atoms.Clone(),
		Heap:      img.Heap.Clone(),
		Realm:     img.Realm,
		Names:     img.Names,
		GlobalMap: globalMap,
		CharStrs:  charStrs,
		Hooks:     DefaultModuleHooks(),
	}
}
