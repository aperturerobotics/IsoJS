package run

// Run identifies one run and holds the metadata it reports.
type Run struct {
	// ID is the run's id.
	ID       string
	metadata Data
}

// NewRun returns a run record.
func NewRun(id string, metadata Data) *Run { return &Run{ID: id, metadata: metadata} }

// Metadata returns the run's metadata.
func (r *Run) Metadata() Data { return r.metadata }

// SetMetadata replaces the run's metadata.
func (r *Run) SetMetadata(d Data) { r.metadata = d }
