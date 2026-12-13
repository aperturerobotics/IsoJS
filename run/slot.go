package run

// Slot is a packed stack slot.
type Slot struct{ val Value }

// Get unpacks the slot's value.
func (s Slot) Get() Value { return s.val }

// Float returns the slot's numeric payload.
func (s Slot) Float() float64 { return s.val.Num }

// Obj returns the object id when the slot holds an object.
func (s Slot) Obj() (ID, bool) { return s.val.AsObj() }
