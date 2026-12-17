// Package store reads and writes tmr's data file, db.json, keeps the undo
// history beside it, and locks it so two tmr processes never overwrite each
// other's changes.
//
// The format is the one tmr has written since schema v3 (tmr 1.16, in Node):
// both can read and write the same file, the same history and the same lock.
//
//	~/.config/tmr/db.json          the tasks and settings, readable only by you
//	~/.config/tmr/db.json.bak      the version before the last change
//	~/.config/tmr/db.json.lock     held while a command changes the file
//	~/.config/tmr/history/         the last 100 versions, for tmr undo and redo
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
)

// SchemaVersion is the data format written. v2 gave tasks a numeric id and the
// file nextId; v3 gave tasks tags, and older versions refuse v3 files instead
// of dropping the tags.
const SchemaVersion = 3

// Store is a data folder.
type Store struct{ Dir string }

// Default is the data folder: $TMR_HOME, else $XDG_CONFIG_HOME/tmr, else
// ~/.config/tmr.
func Default() Store {
	if d := os.Getenv("TMR_HOME"); d != "" {
		return Store{Dir: d}
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = os.TempDir()
		}
		base = filepath.Join(home, ".config")
	}
	return Store{Dir: filepath.Join(base, "tmr")}
}

// DBPath is the data file.
func (s Store) DBPath() string { return filepath.Join(s.Dir, "db.json") }

// BackupPath is the version before the last change.
func (s Store) BackupPath() string { return s.DBPath() + ".bak" }

// LockPath is the lock file.
func (s Store) LockPath() string { return s.DBPath() + ".lock" }

// HistoryDir holds the undo and redo snapshots.
func (s Store) HistoryDir() string { return filepath.Join(s.Dir, "history") }

func (s Store) historyIndex() string { return filepath.Join(s.HistoryDir(), "index.json") }

// ───────────────────────── reading ─────────────────────────

// Load reads the data file. A missing file is an empty DB.
func (s Store) Load() (*model.DB, error) {
	file := s.DBPath()
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return model.New(), nil
	}
	if err != nil {
		return nil, fail.New("Could not read %s: %v", file, err)
	}
	return Parse(data, file, s.BackupPath())
}

// rawDB is the file's top level, with tasks kept raw to read them in order.
type rawDB struct {
	Version any                        `json:"version"`
	NextID  any                        `json:"nextId"`
	Tasks   json.RawMessage            `json:"tasks"`
	Config  map[string]json.RawMessage `json:"config"`
}

// Parse reads the content of a data file, file and backup naming them in
// messages. Whatever it cannot make sense of is dropped or repaired, as tmr
// always has: invalid sessions go, an open session that is not the last is
// closed when the next one starts, and tasks without a unique id get one.
func Parse(data []byte, file, backup string) (*model.DB, error) {
	var raw rawDB
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] != '{' && json.Valid(t) {
		return nil, fail.New("%s is corrupted: expected a JSON object", file)
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fail.New("%s is not valid JSON (%v).\n  The previous version is in %s — run `tmr undo` to restore it.", file, err, backup)
	}
	if v, ok := number(raw.Version); ok && v > SchemaVersion {
		return nil, fail.New("%s was written by a newer version of tmr (schema v%v). Please upgrade tmr.", file, v)
	}
	db := model.New()
	if n, ok := number(raw.NextID); ok && n == math.Trunc(n) && n > 0 && n < 1e9 {
		db.NextID = int(n)
	}
	if err := readTasks(raw.Tasks, db, file); err != nil {
		return nil, err
	}
	for k, v := range raw.Config {
		var x any
		if json.Unmarshal(v, &x) == nil {
			db.Config.Set(k, x) // a value of the wrong type is ignored
		}
	}
	db.AssignIDs()
	return db, nil
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		var f float64
		if _, err := fmt.Sscan(x, &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

// readTasks reads the tasks object in its order: the order tasks were added.
func readTasks(data json.RawMessage, db *model.DB, file string) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return fail.New("%s is corrupted: tasks is not an object", file)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return fail.New("%s is corrupted: %v", file, err)
		}
		key, _ := tok.(string)
		var body json.RawMessage
		if err := dec.Decode(&body); err != nil {
			return fail.New("%s is corrupted: %v", file, err)
		}
		var rt rawTask
		if t := bytes.TrimSpace(body); len(t) == 0 || t[0] != '{' || json.Unmarshal(body, &rt) != nil {
			return fail.New("%s is corrupted: task %q is not an object", file, key)
		}
		t := rt.normalize(key)
		if old := db.Get(t.Key); old != nil { // a later duplicate replaces it, in place
			*old = *t
		} else {
			db.Tasks = append(db.Tasks, t)
		}
	}
	return nil
}

// rawTask is a task as stored; every field may be missing or malformed.
type rawTask struct {
	ID          any `json:"id"`
	Key         any `json:"key"`
	Description any `json:"description"`
	Tags        any `json:"tags"`
	CreatedAt   any `json:"createdAt"`
	FinishedAt  any `json:"finishedAt"`
	Due         any `json:"due"`
	Estimate    any `json:"estimate"`
	Sessions    any `json:"sessions"`
	Adjustments any `json:"adjustments"`
}

// ParseTime reads a stored moment: an ISO 8601 date, as tmr writes them. It is
// returned in local time, as everything that shows or splits days expects.
func ParseTime(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
		loc := time.Local
		if layout == "2006-01-02" {
			loc = time.UTC // as JavaScript reads a bare date
		}
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t.Local(), true
		}
	}
	return time.Time{}, false
}

// FormatTime writes a moment as JavaScript's toISOString does:
// 2026-12-05T13:54:44.395Z.
func FormatTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (rt *rawTask) normalize(mapKey string) *model.Task {
	sessions, _ := rt.Sessions.([]any)
	adjustments, _ := rt.Adjustments.([]any)
	t := &model.Task{Key: mapKey, Tags: []string{}}
	if id, ok := rt.ID.(float64); ok && id == math.Trunc(id) && id > 0 && id < 1e9 {
		t.ID = int(id)
	}
	if k, ok := rt.Key.(string); ok && strings.TrimSpace(k) != "" {
		t.Key = k
	}
	t.Description, _ = rt.Description.(string)
	if tags, ok := rt.Tags.([]any); ok {
		for _, g := range tags {
			if s, ok := g.(string); ok && s != "" {
				replaced := false
				for i, have := range t.Tags { // the last spelling wins, in the first one's place
					if strings.EqualFold(have, s) {
						t.Tags[i], replaced = s, true
					}
				}
				if !replaced {
					t.Tags = append(t.Tags, s)
				}
			}
		}
	}
	for _, raw := range sessions {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		start, ok := ParseTime(m["start"])
		if !ok {
			continue
		}
		end, _ := ParseTime(m["end"])
		t.Sessions = append(t.Sessions, model.Session{Start: start, End: end})
	}
	for i := range t.Sessions { // only the last session may be open
		if t.Sessions[i].End.IsZero() && i < len(t.Sessions)-1 {
			t.Sessions[i].End = t.Sessions[i+1].Start
		}
	}
	for _, raw := range adjustments {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ms, ok := m["ms"].(float64)
		at, okAt := ParseTime(m["at"])
		if !ok || !okAt || math.IsInf(ms, 0) || math.Abs(ms) > 1e15 {
			continue
		}
		note, _ := m["note"].(string)
		t.Adjustments = append(t.Adjustments, model.Adjustment{D: time.Duration(math.Round(ms)) * time.Millisecond, At: at, Note: note})
	}
	if c, ok := ParseTime(rt.CreatedAt); ok {
		t.CreatedAt = c
	} else if len(t.Sessions) > 0 {
		t.CreatedAt = t.Sessions[0].Start
	} else if len(t.Adjustments) > 0 {
		t.CreatedAt = t.Adjustments[0].At
	} else {
		t.CreatedAt = time.Now()
	}
	// A finished task can't have a running session.
	if f, ok := ParseTime(rt.FinishedAt); ok && t.Open() == nil {
		t.FinishedAt = f
	}
	t.Due, _ = ParseTime(rt.Due)
	if e, ok := rt.Estimate.(float64); ok && e > 0 && e < 1e15 {
		t.Estimate = time.Duration(math.Round(e)) * time.Millisecond
	}
	return t
}

// ───────────────────────── writing ─────────────────────────

type jsonSession struct {
	Start string `json:"start"`
	End   string `json:"end,omitempty"`
}

type jsonAdjustment struct {
	Ms   int64  `json:"ms"`
	At   string `json:"at"`
	Note string `json:"note"`
}

type jsonTask struct {
	ID          int              `json:"id"`
	Key         string           `json:"key"`
	Description string           `json:"description"`
	Tags        []string         `json:"tags"`
	CreatedAt   string           `json:"createdAt"`
	FinishedAt  *string          `json:"finishedAt"`
	Due         *string          `json:"due"`
	Estimate    *int64           `json:"estimate"`
	Sessions    []jsonSession    `json:"sessions"`
	Adjustments []jsonAdjustment `json:"adjustments"`
}

func optTime(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := FormatTime(t)
	return &s
}

// TaskJSON is a task as the data file (and tmr export) stores it.
func TaskJSON(t *model.Task) any {
	jt := jsonTask{ID: t.ID, Key: t.Key, Description: t.Description, Tags: t.Tags, CreatedAt: FormatTime(t.CreatedAt),
		FinishedAt: optTime(t.FinishedAt), Due: optTime(t.Due), Sessions: SessionsJSON(t), Adjustments: AdjustmentsJSON(t)}
	if jt.Tags == nil {
		jt.Tags = []string{}
	}
	if t.Estimate > 0 {
		ms := t.Estimate.Milliseconds()
		jt.Estimate = &ms
	}
	return jt
}

// SessionsJSON is a task's sessions as stored.
func SessionsJSON(t *model.Task) []jsonSession {
	out := make([]jsonSession, 0, len(t.Sessions))
	for _, s := range t.Sessions {
		js := jsonSession{Start: FormatTime(s.Start)}
		if !s.End.IsZero() {
			js.End = FormatTime(s.End)
		}
		out = append(out, js)
	}
	return out
}

// AdjustmentsJSON is a task's adjustments as stored.
func AdjustmentsJSON(t *model.Task) []jsonAdjustment {
	out := make([]jsonAdjustment, 0, len(t.Adjustments))
	for _, a := range t.Adjustments {
		out = append(out, jsonAdjustment{Ms: a.D.Milliseconds(), At: FormatTime(a.At), Note: a.Note})
	}
	return out
}

// Marshal is v as JSON without HTML escaping (tmr writes "<" as it is).
func Marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return bytes.TrimRight(b.Bytes(), "\n")
}

// Indent is v as indented JSON with a final newline, as tmr prints it.
func Indent(v any) []byte { return indent(Marshal(v)) }

func indent(compact []byte) []byte {
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return append(compact, '\n')
	}
	out.WriteByte('\n')
	return out.Bytes()
}

// Encode is the content of a data file holding db: tasks in their order, and
// only the settings that differ from the defaults.
func Encode(db *model.DB) []byte {
	db.AssignIDs()
	var b bytes.Buffer
	fmt.Fprintf(&b, `{"version":%d,"nextId":%d,"tasks":{`, SchemaVersion, db.NextID)
	for i, t := range db.Tasks {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(Marshal(t.Key))
		b.WriteByte(':')
		b.Write(Marshal(TaskJSON(t)))
	}
	b.WriteString(`},"config":{`)
	def, n := model.Defaults(), 0
	for _, k := range model.ConfigKeys {
		if v := db.Config.Get(k); v != def.Get(k) {
			if n > 0 {
				b.WriteByte(',')
			}
			b.Write(Marshal(k))
			b.WriteByte(':')
			b.Write(Marshal(v))
			n++
		}
	}
	b.WriteString("}}")
	return indent(b.Bytes())
}

// writeAtomic replaces file with data, readable only by its owner: written to
// a temporary file, flushed to disk, then renamed over it, so a crash leaves
// either the old file or the new one, never half of one.
func writeAtomic(file string, data []byte) error {
	tmp := fmt.Sprintf("%s.%d.tmp", file, os.Getpid())
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	return os.Chmod(to, 0o600)
}

// Save writes db atomically. The version it replaces goes on the undo stack,
// labelled with the command that changed it, and stays in db.json.bak. Call it
// while holding the lock.
func (s Store) Save(db *model.DB, command string) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fail.New("Could not create %s: %v", s.Dir, err)
	}
	file := s.DBPath()
	if _, err := os.Stat(file); err == nil {
		at := time.Now().UnixMilli()
		h := s.ReadHistory()
		snap, err := s.snapshot(at)
		if err != nil {
			return fail.New("Could not keep the undo history in %s: %v", s.HistoryDir(), err)
		}
		h.Undo = append(h.Undo, Entry{File: snap, At: at, Command: command})
		s.drop(h.Redo) // a new change makes the undone ones unreachable, as in an editor
		h.Redo = nil
		if extra := len(h.Undo) - HistorySize; extra > 0 {
			s.drop(h.Undo[:extra])
			h.Undo = h.Undo[extra:]
		}
		if err := s.writeHistory(h); err != nil {
			return fail.New("Could not write %s: %v", s.historyIndex(), err)
		}
		if err := copyFile(file, s.BackupPath()); err != nil {
			return fail.New("Could not write %s: %v", s.BackupPath(), err)
		}
	}
	if err := writeAtomic(file, Encode(db)); err != nil {
		return fail.New("Could not write %s: %v", file, err)
	}
	return nil
}
