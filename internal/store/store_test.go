package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/model"
)

func temp(t *testing.T) Store { return Store{Dir: t.TempDir()} }

func TestFixturesLoadAndKeepEveryMillisecond(t *testing.T) {
	files, _ := filepath.Glob("testdata/db-*.json")
	if len(files) < 4 {
		t.Fatalf("fixtures missing: %v", files)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		db, err := Parse(data, f, f+".bak")
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if len(db.Tasks) != 4 {
			t.Fatalf("%s: %d tasks", f, len(db.Tasks))
		}
		order := []string{"Database Task", "Git Task", "Redis Task", "Running Task"}
		hadIDs := strings.Contains(string(data), `"nextId"`) // older files get ids oldest first
		for i, task := range db.Tasks {
			if task.Key != order[i] || (hadIDs && task.ID != i+1) {
				t.Errorf("%s: task %d is %q t%d, want %q t%d", f, i, task.Key, task.ID, order[i], i+1)
			}
		}
		if s := db.Get("Running Task").Status(); s != model.Running {
			t.Errorf("%s: Running Task is %s", f, s)
		}
		if s := db.Get("Redis Task").Status(); s != model.Finished {
			t.Errorf("%s: Redis Task is %s", f, s)
		}
		if a := db.Get("Database Task").Adjustments; len(a) != 1 || a[0].D != -5*time.Minute || a[0].Note != "break" {
			t.Errorf("%s: adjustment %+v", f, a)
		}
		// Written back, every moment is the same, to the millisecond.
		again, err := Parse(Encode(db), f, "")
		if err != nil {
			t.Fatal(err)
		}
		var a, b any
		json.Unmarshal(Encode(db), &a)
		json.Unmarshal(Encode(again), &b)
		if fmt.Sprint(a) != fmt.Sprint(b) {
			t.Errorf("%s does not round-trip", f)
		}
		orig := map[string]any{}
		json.Unmarshal(data, &orig)
		for key, raw := range orig["tasks"].(map[string]any) {
			for i, s := range raw.(map[string]any)["sessions"].([]any) {
				want := s.(map[string]any)["start"].(string)
				if got := FormatTime(db.Get(key).Sessions[i].Start); got != want {
					t.Errorf("%s: %s session %d starts %s, want %s", f, key, i, got, want)
				}
			}
		}
	}
}

func TestEncodeMatchesNodeLayout(t *testing.T) {
	db := model.New()
	at := time.Date(2026, 12, 5, 13, 54, 44, 395e6, time.UTC)
	task := db.Add(model.NewTask("a <b> & c", at))
	task.Sessions = []model.Session{{Start: at, End: at.Add(time.Minute)}, {Start: at.Add(2 * time.Minute)}}
	task.Tags = []string{"x"}
	db.Config.Threshold = "8h"
	db.Config.Theme = "light"
	got := string(Encode(db))
	want := `{
  "version": 3,
  "nextId": 2,
  "tasks": {
    "a <b> & c": {
      "id": 1,
      "key": "a <b> & c",
      "description": "",
      "tags": [
        "x"
      ],
      "createdAt": "2026-12-05T13:54:44.395Z",
      "finishedAt": null,
      "due": null,
      "estimate": null,
      "sessions": [
        {
          "start": "2026-12-05T13:54:44.395Z",
          "end": "2026-12-05T13:55:44.395Z"
        },
        {
          "start": "2026-12-05T13:56:44.395Z"
        }
      ],
      "adjustments": []
    }
  },
  "config": {
    "threshold": "8h",
    "theme": "light"
  }
}
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestBadFilesFailSafely(t *testing.T) {
	cases := map[string]string{
		`{nope`:                       "not valid JSON",
		`[]`:                          "expected a JSON object",
		`{"version": 9, "tasks": {}}`: "newer version",
		`{"tasks": {"a": 3}}`:         "is not an object",
		`{"tasks": {"a": {"sessions": [{"start": "garbage"}, {"start": "2026-12-01T10:00:00Z"}, {"start": "2026-12-01T11:00:00Z", "end": "2026-12-01T12:00:00Z"}], "adjustments": [{"ms": "x"}], "tags": ["A", "a", 3, ""]}}}`: "",
	}
	for in, msg := range cases {
		db, err := Parse([]byte(in), "db.json", "db.json.bak")
		if msg == "" {
			if err != nil {
				t.Errorf("%s: %v", in, err)
				continue
			}
			task := db.Get("a")
			if len(task.Sessions) != 2 || task.Sessions[0].End.IsZero() || len(task.Adjustments) != 0 || len(task.Tags) != 1 || task.Tags[0] != "a" {
				t.Errorf("repairs: %+v", task)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: error %v, want %q", in, err, msg)
		}
	}
}

func TestOldFileWithoutIDsGetsThemOldestFirst(t *testing.T) {
	db, err := Parse([]byte(`{"tasks": {
		"b": {"createdAt": "2026-12-02T00:00:00Z"},
		"a": {"createdAt": "2026-12-01T00:00:00Z"},
		"c": {"id": 7, "createdAt": "2026-11-01T00:00:00Z"}}}`), "db.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if db.Get("a").ID != 8 || db.Get("b").ID != 9 || db.Get("c").ID != 7 || db.NextID != 10 {
		t.Errorf("ids: a=%d b=%d c=%d next=%d", db.Get("a").ID, db.Get("b").ID, db.Get("c").ID, db.NextID)
	}
}

func TestSaveKeepsHistoryAndPrivacy(t *testing.T) {
	s := temp(t)
	now := time.Now()
	for i := range HistorySize + 5 {
		db, err := s.Load()
		if err != nil {
			t.Fatal(err)
		}
		db.Add(model.NewTask(fmt.Sprint("task ", i), now))
		if err := s.Save(db, fmt.Sprint("tmr new task ", i)); err != nil {
			t.Fatal(err)
		}
	}
	h := s.ReadHistory()
	if len(h.Undo) != HistorySize {
		t.Fatalf("%d undo entries", len(h.Undo))
	}
	snaps, _ := filepath.Glob(filepath.Join(s.HistoryDir(), "*-*.json"))
	if len(snaps) != HistorySize {
		t.Errorf("%d snapshots on disk", len(snaps))
	}
	for _, f := range []string{s.DBPath(), s.BackupPath(), snaps[0]} {
		if fi, err := os.Stat(f); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, fi.Mode(), err)
		}
	}
	done, err := s.Travel(Undo, 3)
	if err != nil || len(done) != 3 || done[0].Command != "tmr new task 104" {
		t.Fatalf("undo: %+v %v", done, err)
	}
	db, _ := s.Load()
	if len(db.Tasks) != 102 {
		t.Errorf("after undo 3: %d tasks", len(db.Tasks))
	}
	if done, err := s.Travel(Redo, 1); err != nil || done[0].Command != "tmr new task 102" {
		t.Errorf("redo: %+v %v", done, err)
	}
	db, _ = s.Load()
	db.Add(model.NewTask("new", now))
	s.Save(db, "tmr new new")
	if _, err := s.Travel(Redo, 1); err == nil || !strings.Contains(err.Error(), "Nothing to redo") {
		t.Errorf("a change after undo drops the redo stack: %v", err)
	}
}

func TestUndoFallsBackToTheBackupOnce(t *testing.T) {
	s := temp(t)
	os.WriteFile(s.DBPath(), []byte(`{"tasks": {"new": {}}}`), 0o600)
	os.WriteFile(s.BackupPath(), []byte(`{"tasks": {"old": {}}}`), 0o600)
	if _, err := s.Travel(Undo, 1); err != nil {
		t.Fatal(err)
	}
	db, _ := s.Load()
	if db.Get("old") == nil {
		t.Error("the backup should be back")
	}
}

const dead = 1<<22 + 12345 // no process has this pid

func age(t *testing.T, path string, d time.Duration) {
	ts := time.Now().Add(-d)
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatal(err)
	}
}

func TestLock(t *testing.T) {
	s := temp(t)
	lock := s.LockPath()

	// A lock left by a dead process is taken over once it is old.
	os.WriteFile(lock, []byte(fmt.Sprint(dead)), 0o600)
	age(t, lock, 5*time.Second)
	unlock, err := s.Lock(500 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if exists(lock) {
		t.Error("released afterwards")
	}

	// A fresh lock is never stale, even with a dead pid: its owner may have just taken it.
	os.WriteFile(lock, []byte(fmt.Sprint(dead)), 0o600)
	if _, err := s.Lock(200 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "Another tmr process") {
		t.Errorf("fresh lock: %v", err)
	}

	// An empty lock (owner not written yet) is waited for, not removed.
	os.WriteFile(lock, nil, 0o600)
	age(t, lock, 5*time.Second)
	if _, err := s.Lock(200 * time.Millisecond); err == nil {
		t.Error("an empty lock should be waited for")
	}
	if !exists(lock) {
		t.Error("an empty lock should stay")
	}

	// A lock released while we wait is simply retried.
	go func() { time.Sleep(100 * time.Millisecond); os.Remove(lock) }()
	unlock, err = s.Lock(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// We never release a lock another process holds.
	os.WriteFile(lock, []byte(fmt.Sprint(dead)), 0o600)
	unlock()
	if data, _ := os.ReadFile(lock); string(data) != fmt.Sprint(dead) {
		t.Error("someone else's lock was released")
	}
}

func FuzzParse(f *testing.F) {
	files, _ := filepath.Glob("testdata/db-*.json")
	for _, file := range files {
		data, _ := os.ReadFile(file)
		f.Add(data)
	}
	f.Add([]byte(`{"tasks": {"a": {"sessions": [{"start": "2026-12-01T10:00:00Z"}], "estimate": 1e300, "id": -1}}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		db, err := Parse(data, "db.json", "db.json.bak")
		if err != nil {
			return
		}
		again, err := Parse(Encode(db), "db.json", "")
		if err != nil {
			t.Fatalf("what tmr writes it must read: %v\n%s", err, Encode(db))
		}
		if len(again.Tasks) != len(db.Tasks) {
			t.Fatalf("%d tasks became %d", len(db.Tasks), len(again.Tasks))
		}
	})
}
