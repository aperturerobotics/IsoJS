//go:build race

package conformance

// slowdown scales the time limits of a run: the race detector makes a case
// that runs for a second take several.
const slowdown = 10
