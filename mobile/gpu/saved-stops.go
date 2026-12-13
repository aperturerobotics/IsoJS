package gpu

// SavedStops records all persisted stops for a run's snapshot.
type SavedStops struct {
	// All is the stop of every canvas of the run, if an error stopped them all.
	All *SavedStop
	// Canvases is the stops of single canvases, by canvas key.
	Canvases map[string]SavedStop
}

// Clone returns a deep copy of SavedStops.
func (s SavedStops) Clone() SavedStops {
	// Copy optional all-canvases stop and per-canvas map.
	out := SavedStops{}
	if s.All != nil {
		cp := *s.All
		out.All = &cp
	}
	if len(s.Canvases) > 0 {
		out.Canvases = make(map[string]SavedStop, len(s.Canvases))
		for k, v := range s.Canvases {
			out.Canvases[k] = v
		}
	}
	return out
}
