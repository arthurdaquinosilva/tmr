package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
)

// HistorySize is how many changes tmr undo can go back.
const HistorySize = 100

// Entry is one snapshot of db.json: as it was before a change (on the undo
// stack) or after it (on the redo stack).
type Entry struct {
	File    string `json:"file"`    // in the history folder
	At      int64  `json:"at"`      // when the change was made, in Unix milliseconds
	Command string `json:"command"` // the command that made it, as typed
}

// Time is when the change was made.
func (e Entry) Time() time.Time { return time.UnixMilli(e.At) }

// History is the undo and redo stacks, oldest first.
type History struct {
	Undo []Entry `json:"undo"`
	Redo []Entry `json:"redo"`
}

var reSnapshot = regexp.MustCompile(`^[\w.-]+$`)

// ReadHistory reads the stacks; a missing or damaged index is empty.
func (s Store) ReadHistory() History {
	var h History
	data, err := os.ReadFile(s.historyIndex())
	if err != nil || json.Unmarshal(data, &h) != nil {
		return History{}
	}
	valid := func(in []Entry) []Entry {
		var out []Entry
		for _, e := range in {
			if reSnapshot.MatchString(e.File) && e.File != "index.json" {
				out = append(out, e)
			}
		}
		return out
	}
	return History{Undo: valid(h.Undo), Redo: valid(h.Redo)}
}

func (s Store) writeHistory(h History) error {
	if h.Undo == nil {
		h.Undo = []Entry{}
	}
	if h.Redo == nil {
		h.Redo = []Entry{}
	}
	return writeAtomic(s.historyIndex(), Indent(h))
}

var snapSeq int

// snapshot copies db.json into the history folder and returns its name.
func (s Store) snapshot(at int64) (string, error) {
	if err := os.MkdirAll(s.HistoryDir(), 0o700); err != nil {
		return "", err
	}
	snapSeq++
	name := fmt.Sprintf("%d-%d-%d.json", at, os.Getpid(), snapSeq)
	return name, copyFile(s.DBPath(), filepath.Join(s.HistoryDir(), name))
}

func (s Store) drop(entries []Entry) {
	for _, e := range entries {
		os.Remove(filepath.Join(s.HistoryDir(), e.File))
	}
}

// restore puts a snapshot back as db.json, atomically, and deletes it.
func (s Store) restore(e Entry) error {
	data, err := os.ReadFile(filepath.Join(s.HistoryDir(), e.File))
	if err != nil {
		return fail.New("The undo history lost %s: %v", e.File, err)
	}
	if err := writeAtomic(s.DBPath(), data); err != nil {
		return err
	}
	os.Remove(filepath.Join(s.HistoryDir(), e.File))
	return nil
}

// Undo and Redo name the directions of Travel.
const (
	Undo = "undo"
	Redo = "redo"
)

// Travel steps back (Undo) or forward (Redo) up to steps changes and returns
// the entries applied, most recent first. Call it while holding the lock.
func (s Store) Travel(direction string, steps int) ([]Entry, error) {
	h := s.ReadHistory()
	from, to := &h.Undo, &h.Redo
	if direction == Redo {
		from, to = &h.Redo, &h.Undo
	}
	if len(*from) == 0 {
		// Data from before tmr kept a history: fall back to the single backup, once.
		if direction == Undo && len(h.Redo) == 0 && exists(s.BackupPath()) && !exists(s.historyIndex()) {
			at, err := s.SwapWithBackup()
			if err != nil {
				return nil, err
			}
			return []Entry{{At: at.UnixMilli()}}, nil
		}
		if direction == Undo {
			return nil, fail.New("Nothing to undo")
		}
		return nil, fail.New("Nothing to redo")
	}
	var done []Entry
	for i := 0; i < steps && len(*from) > 0; i++ {
		e := (*from)[len(*from)-1]
		*from = (*from)[:len(*from)-1]
		snap, err := s.snapshot(time.Now().UnixMilli())
		if err != nil {
			return done, fail.New("Could not keep the undo history in %s: %v", s.HistoryDir(), err)
		}
		*to = append(*to, Entry{File: snap, At: e.At, Command: e.Command})
		if err := s.restore(e); err != nil {
			return done, err
		}
		done = append(done, e)
	}
	return done, s.writeHistory(h)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// SwapWithBackup swaps db.json and db.json.bak, as undo did before the
// history, and returns when the backup was written.
func (s Store) SwapWithBackup() (time.Time, error) {
	file, bak := s.DBPath(), s.BackupPath()
	st, err := os.Stat(bak)
	if err != nil {
		return time.Time{}, fail.New("Nothing to undo yet")
	}
	tmp := fmt.Sprintf("%s.%d.swap", file, os.Getpid())
	if exists(file) {
		if err := os.Rename(file, tmp); err != nil {
			return time.Time{}, err
		}
	}
	if err := os.Rename(bak, file); err != nil {
		return time.Time{}, err
	}
	if exists(tmp) {
		if err := os.Rename(tmp, bak); err != nil && !errors.Is(err, os.ErrNotExist) {
			return time.Time{}, err
		}
	}
	return st.ModTime(), nil
}
