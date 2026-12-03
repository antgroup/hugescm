//go:build !linux && !darwin

package worktree

import "errors"

// errNoTrash marks a platform without an implemented trash; callers
// offer the permanent delete instead.
var errNoTrash = errors.New("the platform trash is not available")

func trashAvailable(string) bool { return false }

func trashMove(string) error { return errNoTrash }
