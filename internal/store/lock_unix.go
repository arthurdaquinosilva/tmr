//go:build unix

package store

import (
	"errors"
	"syscall"
)

// alive reports whether a process with this pid exists (EPERM: it does, as
// another user's).
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// busy reports whether creating the lock failed because it is in use in a way
// O_EXCL does not report as "exists". Never, on Unix.
func busy(error) bool { return false }
