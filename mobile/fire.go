package mobile

// Fire describes the callback or control notification triggered at a deadline.
type Fire struct {
	Kind    FireKind
	Wake    func()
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
