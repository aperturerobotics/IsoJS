package mobile

// Fire describes the callback or control notification triggered at a deadline.
type Fire struct {
	// Kind is which action the fire performs.
	Kind FireKind
	// Wake is called for FireWake.
	Wake func()
	// Control is notified for FireWatch and FireDue.
	Control Control
}

func (f Fire) run() {
	switch f.Kind {
	case FireWake:
		if f.Wake != nil {
			f.Wake()
		}
	case FireWatch:
		if f.Control != nil {
			f.Control.Watch()
		}
	case FireDue:
		if f.Control != nil {
			f.Control.Due()
		}
	}
}
