package conversion

import "github.com/aperturerobotics/isojs/vm"

// Replayer runs a restartable built-in, rewinding VM fuel on replay so conversions
// are never double-charged.
type Replayer struct {
	answers []vm.Value
	cursor  int
	saved   Meter
}

// Next returns the next pre-recorded answer if available, else evaluates v via ToPrimitive.
func (r *Replayer) Next(m *vm.VM, v vm.Value, hint vm.Hint) (vm.Value, error) {
	// Replay previously recorded primitive answers in order.
	if r.cursor < len(r.answers) {
		ans := r.answers[r.cursor]
		r.cursor++
		if r.cursor == len(r.answers) {
			m.Host.Meter = r.saved
		}
		return ans, nil
	}
	ans, err := ToPrimitive(m, v, hint)
	if err != nil {
		return vm.Undef(), err
	}
	r.answers = append(r.answers, ans)
	r.cursor = len(r.answers)
	return ans, nil
}

// BeginReplay resets the replay cursor and snapshots the current VM meter.
func (r *Replayer) BeginReplay(m *vm.VM) {
	r.cursor = 0
	r.saved = m.Host.Meter
}
