package vm

// JobQueue is the VM's FIFO microtask queue, a ring over one backing array
// whose length is a power of two. A job runs in place: Take moves the head
// past the job and pins its slot, and Release clears the slot once the job
// returns, so the collector marks a running job where it sits and no job
// is copied out of the queue. A run that enqueues the next job from the
// one running, as every await does, alternates between two slots and never
// allocates.
//
// The ring is full when the pending jobs reach back to the oldest pinned
// slot. Add then moves the pinned jobs, without the released slots between
// them, and the pending jobs into a new array of at least twice their
// number. The running jobs keep reading the old array, whose contents stay
// as they were; the new copies are what the mark reads and Release clears.
// Jobs run nested, as a native that drains the queue does, so pins form a
// stack and Release pops the innermost.
type JobQueue struct {
	// buf is the ring; its length is zero or a power of two.
	buf []Job
	// head is the slot of the oldest pending job.
	head int
	// n is the number of pending jobs.
	n int
	// pins holds the slot of each running job, innermost last.
	pins []int32
}

// Len returns the number of pending jobs.
func (q *JobQueue) Len() int {
	return q.n
}

// At returns the i'th pending job, oldest first. The pointer is valid
// until the next Push, Add, Take or Reset.
func (q *JobQueue) At(i int) *Job {
	return &q.buf[(q.head+i)&(len(q.buf)-1)]
}

// Push appends job to the end of the queue.
func (q *JobQueue) Push(job Job) {
	*q.Add() = job
}

// Add appends a zero job to the end of the queue and returns it for the
// caller to fill in place, which saves building a Job in a temporary and
// copying it in. The pointer is valid until the next Push, Add, Take or
// Reset. Every free slot is zero, since Release, Reset and the move to a
// new array leave none set, so a free slot needs no clearing.
func (q *JobQueue) Add() *Job {
	// Grow when the next slot is the oldest pinned one or the ring is full.
	tail := (q.head + q.n) & (len(q.buf) - 1)
	if q.n == len(q.buf) || len(q.pins) > 0 && tail == int(q.pins[0]) {
		q.grow()
		tail = q.head + q.n
	}
	q.n++
	return &q.buf[tail]
}

// grow moves the pinned and pending jobs to the start of a new array with
// room for at least as many again.
func (q *JobQueue) grow() {
	// Size the new array for the jobs it keeps.
	keep := len(q.pins) + q.n
	size := 8
	for size < 2*keep {
		size *= 2
	}
	buf := make([]Job, size)

	// Pinned jobs first, innermost last, then the pending jobs in order.
	for i, p := range q.pins {
		buf[i] = q.buf[p]
		q.pins[i] = int32(i)
	}
	if q.n > 0 {
		first := min(q.n, len(q.buf)-q.head)
		copy(buf[len(q.pins):], q.buf[q.head:q.head+first])
		if q.n > first {
			copy(buf[len(q.pins)+first:], q.buf[:q.n-first])
		}
	}
	q.buf = buf
	q.head = len(q.pins)
}

// Take removes the oldest job from the pending jobs and returns it,
// pinned in place until the matching Release. The queue must not be
// empty.
func (q *JobQueue) Take() *Job {
	// Advance past the job and pin its slot.
	p := q.head
	q.head = (p + 1) & (len(q.buf) - 1)
	q.n--
	q.pins = append(q.pins, int32(p))
	return &q.buf[p]
}

// Release ends the innermost job Take returned and clears its slot so the
// queue keeps no stale references and Add finds it zero. Only Thrown is a Go
// pointer, so it is cleared on its own and only when set: zeroing the whole
// Job is a typed clear that pays a write barrier scan of the slot whenever
// the garbage collector is marking, while the other fields clear as plain
// memory.
func (q *JobQueue) Release() {
	// Clear the slot field by field, then unpin it.
	n := len(q.pins) - 1
	j := &q.buf[q.pins[n]]
	j.Kind = 0
	j.Reaction = Reaction{}
	j.Outcome = Res{}
	if j.Thrown != nil {
		j.Thrown = nil
	}
	q.pins = q.pins[:n]
}

// Reset drops every pending and running job and keeps the array.
func (q *JobQueue) Reset() {
	// Clear every slot, then empty the queue and its pins.
	clear(q.buf)
	q.head = 0
	q.n = 0
	q.pins = q.pins[:0]
}
