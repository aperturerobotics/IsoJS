//go:build !isojs_checkwalk

package vm

// checkWalk makes arraysWalked read the protector's slots even while it is
// exact, panicking when they changed, so a test build tagged
// isojs_checkwalk finds a write path that skips guard.
const checkWalk = false
