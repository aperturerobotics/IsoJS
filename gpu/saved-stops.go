package gpu

// SavedStops holds all stopped canvases for snapshot persistence.
type SavedStops struct {
	All      *SavedStop
	Canvases []SavedCanvasStop
}
