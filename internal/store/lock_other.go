//go:build !unix

package store

import (
	"errors"
	"os"
)

// alive cannot ask about another process here: a lock with a pid is only stale
// once very old, as one without.
func alive(pid int) bool { return true }

// busy reports a lock file that another process is deleting, which Windows
// refuses to create until it is gone: wait, as for one that exists.
func busy(err error) bool { return errors.Is(err, os.ErrPermission) }
