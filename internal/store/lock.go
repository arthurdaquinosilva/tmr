package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
)

// lockGrace is how old a lock must be before it can be stale: its owner may
// have just created it and not written its pid yet.
const lockGrace = time.Second

// lockInfo is what a lock file says about its owner.
type lockInfo struct {
	fi  os.FileInfo
	age time.Duration
	pid int
}

func readLock(path string) *lockInfo {
	fi, err := os.Stat(path)
	if err != nil {
		return nil // released meanwhile: retry
	}
	data, _ := os.ReadFile(path)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return &lockInfo{fi: fi, age: time.Since(fi.ModTime()), pid: pid}
}

// stale reports whether the lock was left behind by a process that died: it
// is old enough, and its owner is gone (or, with no pid in it, it is very old).
func (l *lockInfo) stale() bool {
	if l == nil || l.age < lockGrace {
		return false
	}
	if l.pid <= 0 {
		return l.age > 30*time.Second
	}
	return !alive(l.pid)
}

// Lock takes the lock on the data file, waiting up to timeout for another tmr
// to release it, like git's index.lock. Hold it for the whole read, change
// and write, so concurrent commands never lose each other's changes; call the
// returned function to release it.
func (s Store) Lock(timeout time.Duration) (unlock func(), err error) {
	path := s.LockPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fail.New("Could not create %s: %v", filepath.Dir(path), err)
	}
	deadline := time.Now().Add(timeout)
	me := os.Getpid()
	for {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, werr := fmt.Fprint(f, me)
			f.Close()
			if werr != nil {
				os.Remove(path)
				return nil, werr
			}
			break
		}
		if !errors.Is(err, os.ErrExist) && !busy(err) {
			return nil, fail.New("Could not lock %s: %v", s.DBPath(), err)
		}
		if info := readLock(path); !busy(err) && info.stale() {
			// Remove only the lock judged stale: if another process took the
			// lock meanwhile, the file is a new one and stays.
			if now := readLock(path); now != nil && os.SameFile(now.fi, info.fi) && now.pid == info.pid && now.stale() {
				os.Remove(path)
			}
			continue
		}
		if time.Now().After(deadline) {
			return nil, fail.New("Another tmr process is using %s.\n  If none is running, delete %s", s.DBPath(), path)
		}
		time.Sleep(25 * time.Millisecond)
	}
	return func() {
		// Release only our own lock, never one another process holds.
		if l := readLock(path); l != nil && l.pid == me {
			os.Remove(path)
		}
	}, nil
}

// LockOwner is the pid in the lock file and how old it is, for tmr doctor;
// ok is false when nothing holds the lock.
func (s Store) LockOwner() (pid int, age time.Duration, stale, ok bool) {
	l := readLock(s.LockPath())
	if l == nil {
		return 0, 0, false, false
	}
	return l.pid, l.age, l.stale(), true
}
