package gpu

// SavedStops holds all stopped canvases for snapshot persistence.
type SavedStops struct {
	// All is the stop of every canvas, if an error stopped them all.
	All *SavedStop
	// Canvases is the stops of single canvases.
	Canvases []SavedCanvasStop
}
