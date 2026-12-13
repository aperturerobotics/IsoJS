package gpu

// SavedCanvasStop pairs a canvas key with its SavedStop.
type SavedCanvasStop struct {
	// Key is the canvas key.
	Key string
	// Stop is the stop of that canvas.
	Stop SavedStop
}
