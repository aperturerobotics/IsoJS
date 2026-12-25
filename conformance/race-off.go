//go:build !race

package conformance

// slowdown scales the time limits of a run; only a race build is slow.
const slowdown = 1
