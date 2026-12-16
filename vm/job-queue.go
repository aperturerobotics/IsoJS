package vm

// JobQueue is the VM's FIFO microtask queue. It owns one backing array: Pop
// advances a head index and clears the slot it leaves, and the head rewinds to
// the start once the queue drains, so a run that enqueues and runs one job at
// a time, as every await does, reuses the same slot and never allocates. Push
// moves the pending jobs down to the start before it would grow the array, so
// the array stays within twice the largest number of jobs pending at once.
type JobQueue struct {
	buf  []Job
	head int
}

// Len returns the number of pending jobs.
func (q *JobQueue) Len() int {
	return len(q.buf) - q.head
}

// Pending returns the pending jobs, oldest first. The slice aliases the queue
// and is valid until the next Push, Pop or Reset.
func (q *JobQueue) Pending() []Job {
	return q.buf[q.head:]
}

// Push appends job to the end of the queue.
func (q *JobQueue) Push(job Job) {
	*q.Add() = job
}

// Add appends a zero job to the end of the queue and returns it for the
// caller to fill in place, which saves building a Job, several hundred
// bytes, in a temporary and copying it in. The pointer is valid until the
// next Push, Add, Pop or Reset. Every slot past len(buf) is zero, since Pop,
// Reset and the reclaim below clear each slot they leave, so a slot within
// capacity needs no clearing.
func (q *JobQueue) Add() *Job {
	// Reclaim the popped prefix before append would reallocate.
	if len(q.buf) == cap(q.buf) && q.head > 0 {
		n := copy(q.buf, q.buf[q.head:])
		clear(q.buf[n:])
		q.buf = q.buf[:n]
		q.head = 0
	}
	if len(q.buf) < cap(q.buf) {
		q.buf = q.buf[:len(q.buf)+1]
	} else {
		q.buf = append(q.buf, Job{})
	}
	return &q.buf[len(q.buf)-1]
}

// Pop removes and returns the oldest job. The queue must not be empty.
func (q *JobQueue) Pop() Job {
	// Take the head job and clear its slot so the queue holds no stale references.
	job := q.buf[q.head]
	q.buf[q.head] = Job{}
	q.head++

	// Rewind to the start of the array once the queue drains.
	if q.head == len(q.buf) {
		q.buf = q.buf[:0]
		q.head = 0
	}
	return job
}

// Reset drops every pending job and keeps the array.
func (q *JobQueue) Reset() {
	clear(q.buf)
	q.buf = q.buf[:0]
	q.head = 0
}
