package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
)

// bench runs tmr in-process on a data folder of its own, at a fixed time that
// tests move with at: Wednesday 25 November 2026, 15:00.
type bench struct {
	t     *testing.T
	now   time.Time
	cols  int
	store store.Store
	tty   bool
	stdin string
}

type result struct {
	code     int
	out, err string
}

func setup(t *testing.T) *bench {
	for _, v := range []string{"COLUMNS", "LINES", "NO_COLOR", "FORCE_COLOR"} {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
	return &bench{t: t, now: time.Date(2026, 11, 25, 15, 0, 0, 0, time.Local), store: store.Store{Dir: t.TempDir()}}
}

func (b *bench) run(args ...string) result {
	b.t.Helper()
	var stdout, stderr strings.Builder
	code := Run(args, Env{Stdout: &stdout, Stderr: &stderr, Stdin: strings.NewReader(b.stdin), StdinTTY: b.tty,
		Columns: func() int { return b.cols }, Rows: func() int { return 0 }, Now: func() time.Time { return b.now },
		Store: b.store, Version: "v9.9.9", LockTimeout: 5 * time.Second})
	return result{code, stdout.String(), stderr.String()}
}

// ok runs a command that must succeed, and returns what it printed.
func (b *bench) ok(args ...string) string {
	b.t.Helper()
	r := b.run(args...)
	if r.code != 0 {
		b.t.Fatalf("tmr %s: exit %d: %s", strings.Join(args, " "), r.code, r.err)
	}
	return r.out
}

// fails runs a command that must fail as a user's mistake (exit 1), saying want.
func (b *bench) fails(want string, args ...string) {
	b.t.Helper()
	r := b.run(args...)
	if r.code != ExitError {
		b.t.Fatalf("tmr %s: exit %d, want 1\n%s%s", strings.Join(args, " "), r.code, r.out, r.err)
	}
	b.match(r.err, want)
}

func (b *bench) match(s, re string) {
	b.t.Helper()
	if !regexp.MustCompile(re).MatchString(s) {
		b.t.Errorf("no match for %s in:\n%s", re, s)
	}
}

func (b *bench) noMatch(s, re string) {
	b.t.Helper()
	if regexp.MustCompile(re).MatchString(s) {
		b.t.Errorf("unexpected match for %s in:\n%s", re, s)
	}
}

func (b *bench) db() *model.DB {
	b.t.Helper()
	db, err := b.store.Load()
	if err != nil {
		b.t.Fatal(err)
	}
	return db
}

func (b *bench) keys() string {
	var k []string
	for _, t := range b.db().Tasks {
		k = append(k, t.Key)
	}
	return strings.Join(k, ",")
}

func (b *bench) json(v any, args ...string) {
	b.t.Helper()
	if err := json.Unmarshal([]byte(b.ok(args...)), v); err != nil {
		b.t.Fatalf("tmr %s: %v", strings.Join(args, " "), err)
	}
}

func TestLifecycleInReport(t *testing.T) {
	b := setup(t)
	b.ok("start", "Database Task", "tuning", "--at", "30m")
	b.ok("start", "Git Task")
	b.ok("pause", "Git Task")
	b.ok("start", "Redis Task")
	b.ok("finish", "Redis Task")
	r := b.ok("report")
	b.match(r, `t1  ● running\s+Database Task\s+tuning`)
	b.match(r, `‖ paused\s+Git Task`)
	b.match(r, `✔ finished\s+Redis Task`)
	b.match(r, `3 tasks · ● 1 running · ‖ 1 paused · ✔ 1 finished\s+Total 00h 30m 00s`)
	b.match(b.ok("report", "-s", "paused"), `1 task · ‖ 1 paused`)
	b.match(b.ok(), `▶ 00:30:00 since 14:30`) // no command is status
}

func TestPauseResumeSwitch(t *testing.T) {
	b := setup(t)
	b.ok("start", "a", "--at", "1h")
	b.ok("start", "b", "--at", "1h")
	b.match(b.ok("pause"), `Paused\s+a[\s\S]*Paused\s+b`)
	b.match(b.ok("resume"), `Resumed\s+(a|b)`)
	if n := len(b.db().ByStatus(model.Running)); n != 1 {
		t.Errorf("%d running, want 1", n)
	}
	o := b.ok("switch", "c")
	b.match(o, `Paused\s+(a|b)`)
	b.match(o, `Started\s+c`)
	b.ok("config", "exclusive", "true")
	b.match(b.ok("start", "d"), `Paused\s+c`)
	b.fails("Too many arguments", "pause", "a", "b") // never pause only the first in silence
}

func TestFinishNeedsOneRunning(t *testing.T) {
	b := setup(t)
	b.fails("Nothing is running", "finish")
	b.ok("start", "a")
	b.ok("start", "b")
	b.fails("2 tasks are running", "finish")
}

func TestAddSubRenameDescLog(t *testing.T) {
	b := setup(t)
	b.ok("add", "api", "1h30m", "meeting")
	b.ok("sub", "api", "15m")
	b.fails("only has 1h 15m", "sub", "api", "5h")
	b.ok("rename", "api", "API", "v2")
	b.ok("desc", "API v2", "new endpoints")
	o := b.ok("log", "api v2")
	b.match(o, `─ API v2 ─+ t1 · ○ idle ─`)
	b.match(o, `new endpoints`)
	b.match(o, `a1\s+25/11\s+—\s+—\s+\+01h 30m 00s\s+meeting`)
	b.match(o, `Total 01h 15m 00s`)
}

func TestDeleteAsks(t *testing.T) {
	b := setup(t)
	for _, k := range []string{"keep", "tmp-1", "tmp-2"} {
		b.ok("add", k, "1m")
	}
	b.fails("Say what to delete", "rm")
	b.fails("--yes", "rm", "tmp-*")
	b.tty, b.stdin = true, "n\n"
	b.match(b.ok("rm", "tmp-*"), `Nothing deleted`)
	b.stdin = "y\n"
	b.match(b.ok("rm", "tmp-*"), `Deleted 2 tasks`)
	if b.keys() != "keep" {
		t.Errorf("left %s", b.keys())
	}
}

func TestImport(t *testing.T) {
	b := setup(t)
	old := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(old, []byte(`{"tasks":{
		"Done Task":{"description":"x","status":"FINISHED","timings":[{"start":"2026-11-21T10:00:00Z","stop":"2026-11-21T10:30:00Z"}]},
		"Open Task":{"description":"","status":"IN_PROGRESS","timings":[{"start":"2026-11-21T11:00:00Z"}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	b.match(b.ok("import", old, "-n"), `Would import 2 tasks`)
	if b.keys() != "" {
		t.Error("a dry run imported")
	}
	o := b.ok("import", old)
	b.match(o, `✔ finished\s+Done Task\s+00h 30m 00s`)
	b.match(o, `● running\s+Open Task`)
	if got := store.FormatTime(b.db().Get("Done Task").FinishedAt); got != "2026-11-21T10:30:00.000Z" {
		t.Errorf("finishedAt %s", got)
	}
	b.match(b.run("import", old).err, "already exists")
}

func TestMistakesAreExplained(t *testing.T) {
	b := setup(t)
	b.fails(`Did you mean pause\?`, "pasue")
	b.fails(`Did you mean status\?`, "stats")
	b.fails(`Missing arguments[\s\S]*--all`, "start")
	b.fails(`quote names with spaces`, "report", "a", "b")
	b.fails(`Invalid time`, "start", "x", "--at", "99h99x")
	b.fails(`Unknown option '--bogus'`, "report", "--bogus")
	b.fails(`Unknown option '-Z'`, "report", "-Z")
	b.fails(`needs a value`, "report", "--since")
	b.fails(`does not take a value`, "report", "--today=1")
	b.fails(`cannot be empty`, "start", "   ")
	b.fails(`greater than zero`, "add", "x", "0")
	b.fails(`needs a terminal`, "ui")
	b.fails(`Unknown --tab`, "ui", "--tab", "nope")

	b.ok("add", "api", "1h")
	b.fails(`Did you mean "api" \(t1\)\?`, "log", "apo")
	r := b.run("start", "apu")
	b.match(r.out, `Started\s+apu`)
	b.match(r.err, `New task "apu"\. Meant api \(t1\)\?`)
	b.noMatch(b.run("start", "something-else").err, `Meant`)
}

func TestOptionForms(t *testing.T) {
	b := setup(t)
	b.ok("add", "api", "1h")
	want := b.ok("report", "--status", "idle", "--rate", "60")
	for _, args := range [][]string{{"report", "-s", "idle", "--rate=60"}, {"report", "-sidle", "--rate", "60"}, {"r", "--rate", "60", "--status=idle"}} {
		if got := b.ok(args...); got != want {
			t.Errorf("tmr %v differs:\n%s", args, got)
		}
	}
	b.ok("new", "--", "-odd-")
	if b.db().Get("-odd-") == nil {
		t.Error("-- did not end the options")
	}
}

func TestUndoRedoHistory(t *testing.T) {
	b := setup(t)
	b.fails("Nothing to undo", "undo")
	b.ok("add", "a", "1m")
	b.ok("add", "b", "1m")
	b.ok("add", "c", "1m", "some note")
	b.ok("rm", "--all", "-y")
	var h struct{ Undo, Redo []struct{ Command string } }
	b.json(&h, "history", "--json")
	var got []string
	for _, e := range h.Undo {
		got = append(got, e.Command)
	}
	if want := []string{"tmr rm --all -y", `tmr add c 1m "some note"`, "tmr add b 1m"}; !reflect.DeepEqual(got, want) {
		t.Errorf("history %q", got)
	}
	expect := func(want string) {
		t.Helper()
		if b.keys() != want {
			t.Errorf("tasks %s, want %s", b.keys(), want)
		}
	}
	b.match(b.ok("undo"), `Undid tmr rm --all -y`)
	expect("a,b,c")
	b.ok("undo")
	expect("a,b")
	b.match(b.ok("undo", "5"), `Undid tmr add b 1m`)
	expect("a")
	b.fails("Nothing to undo", "undo")
	b.match(b.ok("redo", "2"), `Redid tmr add b 1m[\s\S]*Redid tmr add c 1m`)
	expect("a,b,c")
	b.ok("add", "d", "1m") // a new change drops what was left to redo
	b.fails("Nothing to redo", "redo")
	b.fails("not a number", "undo", "x")
	b.match(b.ok("history"), `1\s.*tmr add d 1m`)
}

func TestStatusShortAndJSON(t *testing.T) {
	b := setup(t)
	if o := b.ok("status", "--short"); o != "" {
		t.Errorf("idle prints %q", o)
	}
	b.ok("start", "Deep Work", "--at", "5m")
	b.ok("start", "other", "--at", "1m")
	b.match(b.ok("st", "--short"), `^● (Deep Work|other) 00:0\d:00 \+1\n$`)
	var s struct {
		Tasks []struct{ Status string }
		Today struct{ Seconds, Tasks int }
	}
	b.json(&s, "st", "--json")
	if len(s.Tasks) != 2 || s.Tasks[0].Status != "running" || s.Today.Tasks != 2 || s.Today.Seconds != 360 {
		t.Errorf("%+v", s)
	}
	b.fails("only one of", "st", "--json", "--short")
}

func TestResumeAll(t *testing.T) {
	b := setup(t)
	b.ok("start", "old", "--at", "2h")
	b.ok("pause", "old", "--at", "1h")
	for _, k := range []string{"a", "b", "c"} {
		b.ok("start", k, "--at", "20m")
	}
	b.ok("pause", "--at", "10m")
	o := b.ok("resume", "--all")
	b.match(o, `Resumed\s+a[\s\S]*Resumed\s+b[\s\S]*Resumed\s+c`)
	b.noMatch(o, `old`)
	b.fails("not both", "up", "a", "--all")
	b.ok("config", "exclusive", "true")
	b.ok("pause")
	b.fails("Exclusive mode", "up", "-A")
}

func TestStartAll(t *testing.T) {
	b := setup(t)
	b.ok("start", "paused-one", "--at", "1h")
	b.ok("pause", "paused-one")
	b.ok("new", "idle-one")
	b.ok("start", "done", "--at", "1h")
	b.ok("finish", "done")
	b.ok("start", "already-running")
	o := b.ok("start", "--all")
	b.match(o, `Started\s+idle-one`)
	b.match(o, `Resumed\s+paused-one`)
	b.noMatch(o, `done|already-running`)
	b.fails("Nothing to start", "s", "-A")
	b.fails(".", "start", "x", "--all")
	b.fails(".", "start", "--all", "-x")
	b.ok("pause")
	b.ok("config", "exclusive", "true")
	b.fails("Exclusive mode", "start", "--all")
}

func TestDeleteByRangeMatchesStarts(t *testing.T) {
	b := setup(t)
	b.ok("start", "old", "--at", "2026-10-10 10:00")
	b.ok("pause", "old", "--at", "2026-10-10 11:00")
	b.ok("start", "old")
	b.ok("start", "long-running", "--at", "3h")
	b.ok("start", "fresh", "--at", "90m")
	b.match(b.ok("rm", "--last", "2h", "-y"), `Deleted 1 task`) // the others only ran in it
	if b.keys() != "old,long-running" {
		t.Errorf("left %s", b.keys())
	}
	b.ok("rm", "--today", "-y")
	if b.keys() != "old" {
		t.Errorf("left %s", b.keys())
	}
	b.fails(".", "rm", "--since", "10:00", "--until", "9:00", "-y")
	b.fails(".", "rm", "--today", "--month", "-y")
}

func TestRanges(t *testing.T) {
	b := setup(t)
	b.ok("start", "api", "--at", "2h")
	b.ok("pause", "api", "--at", "1h")
	b.match(b.ok("report", "--last", "30m"), `No tasks matching last 30m`)
	b.match(b.ok("report", "--last", "90m"), `Total 00h 30m 00s`)
	b.match(b.ok("report", "--since", "90m"), `Total 00h 30m 00s`)
	b.match(b.ok("report", "--month"), `Total 01h 00m 00s`)
}

func TestIDs(t *testing.T) {
	b := setup(t)
	b.ok("new", "alpha")
	b.ok("start", "beta")
	b.ok("new", "gamma")
	b.match(b.ok("start", "t1"), `Started\s+alpha \(t1\)`)
	b.match(b.ok("pause", "T1"), `Paused\s+alpha \(t1\)`)
	b.match(b.ok("add", "t3", "15m"), `Added 15m 00s to gamma \(t3\)`)
	b.ok("rm", "t3", "-y")
	b.ok("new", "epsilon")
	if id := b.db().Get("epsilon").ID; id != 4 {
		t.Errorf("id %d: ids must not be reused", id)
	}
	b.fails("reserved for task ids", "new", "t9")
	b.fails(`No task has the id "t99"`, "pause", "t99")
	b.fails(`"alpha" already exists`, "new", "ALPHA")
}

func TestAdjustAllIsAllOrNothing(t *testing.T) {
	b := setup(t)
	b.ok("start", "a", "--at", "1h")
	b.ok("add", "b", "20m")
	b.ok("start", "done", "--at", "1h")
	b.ok("finish", "done")
	o := b.ok("add", "--all", "30m", "stand", "up")
	b.match(o, `to a \(t1\)[\s\S]*to b \(t2\)[\s\S]*2 tasks changed`)
	b.noMatch(o, `done`)
	before, _ := os.ReadFile(b.store.DBPath())
	b.fails(`b \(t2\) has 50m[\s\S]*Nothing was changed`, "sub", "-A", "1h")
	if after, _ := os.ReadFile(b.store.DBPath()); string(after) != string(before) {
		t.Error("a failed sub --all changed the data")
	}
	b.match(b.ok("sub", "-A", "10m", "-s", "finished"), `from done \(t3\)[\s\S]*1 task changed`)
	b.fails(`"b" is not a time`, "add", "--all", "b", "5m")
	b.fails(`only works together with --all`, "add", "b", "5m", "-s", "running")
}

func TestThreshold(t *testing.T) {
	b := setup(t)
	b.ok("start", "long", "--at", "2h")
	b.ok("start", "short", "--at", "10m")
	b.noMatch(b.ok("report"), `⚑`)
	b.ok("config", "threshold", "1h")
	r := b.ok("report")
	b.match(r, `long[^\n]*02h 00m 00s ⚑\s+✔ reached`)
	b.noMatch(r, `short[^\n]*⚑`)
	b.match(b.ok(), `long[^\n]*⚑`)
	b.noMatch(b.ok("report", "--last", "30m"), `⚑`) // compared with the number shown
	b.match(b.ok("config", "threshold", "0"), `threshold = ""`)
	b.fails(".", "config", "threshold", "soon")
}

func TestForecasts(t *testing.T) {
	b := setup(t)
	b.match(b.ok("new", "api", "--due", "20:00", "--target", "3h"), `Forecast: 3h 00m missing · 5h 00m left · ✔ fits`)
	b.match(b.ok("new", "docs", "--due", "21:00", "--estimate", "4h"), `⚑ won't fit: tasks due first need 3h 00m \(one at a time\)`)
	b.ok("add", "api", "90m")
	b.match(b.ok("due", "docs"), `✔ fits`)
	b.ok("start", "late")
	b.ok("due", "late", "2026-11-25 14:00")
	r := b.ok("report")
	b.match(r, `Missing\s+Due\s+Left\s+Forecast`)
	b.match(r, `late\s.*⚑ overdue 1h 00m`)
	b.match(r, `⚑ 1 deadline at risk`)
	b.match(b.ok("config", "parallel", "2"), `parallel = "2"`)
	b.match(b.ok("due"), `Forecast works 2 tasks at once`)
	b.ok("due", "late", "--clear")
	b.noMatch(b.ok("report", "late"), `Forecast`)
	b.fails(".", "due", "api", "banana")
	b.fails(".", "new", "x", "--due", "nope")
	if b.db().Get("x") != nil {
		t.Error("a bad --due left a task")
	}
}

func TestDueAndTargetAll(t *testing.T) {
	b := setup(t)
	b.match(b.ok("due"), `No deadlines or targets yet`)
	b.ok("new", "a")
	b.ok("start", "c")
	b.ok("finish", "c")
	b.match(b.ok("due", "--all", "tomorrow 18:00"), `1 task due`)
	if b.db().Get("a").Due.IsZero() || !b.db().Get("c").Due.IsZero() {
		t.Error("due --all must set unfinished tasks only")
	}
	b.ok("target", "-A", "2h", "-s", "idle")
	b.match(b.ok("due"), `t1\s+a\s.*2h 00m.*1d 03h\s+✔ fits`)
	b.fails("only works together with --all", "due", "-s", "idle")
	b.ok("due", "-A", "--clear")
	if !b.db().Get("a").Due.IsZero() {
		t.Error("not cleared")
	}
}

func TestWorkHours(t *testing.T) {
	b := setup(t)
	b.ok("config", "workHours", "9:00-18:00")
	b.match(b.ok("config", "workHours"), `09:00-18:00`)
	b.fails(".", "config", "workHours", "18:00-9:00")
	b.ok("new", "api", "--due", "3d", "--target", "30h")
	b.match(b.ok("report"), `⚑ won't fit \(.* short\)[\s\S]*Left counts 09:00-18:00 each day`)
}

func TestTags(t *testing.T) {
	b := setup(t)
	b.match(b.ok("start", "api", "REST work", "+clientA", "+billable", "--at", "2h"), `\+clientA \+billable`)
	b.ok("new", "docs", "+ClientA")
	b.ok("add", "docs", "1h")
	b.ok("add", "misc", "20m")
	b.match(b.ok("tag", "misc", "ops"), `\+ops`)
	b.ok("tag", "misc", "--clear")
	b.fails("Invalid tag", "tag", "misc", "+1bad")
	b.fails(`doesn't have \+nope`, "tag", "api", "-r", "nope")
	o := b.ok("report", "+clienta")
	b.match(o, `api[\s\S]*docs`)
	b.noMatch(o, `misc`)
	byTag := b.ok("tag")
	b.match(byTag, `\+clientA\s+2\s.*03h 00m 00s`)
	b.match(byTag, `\(no tag\)\s+1`)
	b.match(byTag, `several tags counts in each`)
	if byTag != b.ok("report", "--by", "tag") {
		t.Error("tmr tag and tmr report --by tag differ")
	}
}

func TestSheet(t *testing.T) {
	b := setup(t)
	b.ok("start", "api", "+clientA", "--at", "2026-11-03 09:00")
	b.ok("pause", "--at", "2026-11-03 12:30")
	b.ok("start", "api", "--at", "2026-11-05 22:00") // over midnight
	b.ok("pause", "--at", "2026-11-06 01:15")
	b.ok("start", "weekend", "--at", "2026-11-07 10:00")
	b.ok("pause", "--at", "2026-11-07 10:30")
	week := []string{"--since", "2026-11-02", "--until", "2026-11-08"}
	o := b.ok(append([]string{"sheet"}, week...)...)
	b.match(o, `Task\s+Mon 02/11\s+Tue 03/11\s+Wed 04/11\s+Thu 05/11\s+Fri 06/11\s+Sat 07/11\s+Total`)
	b.noMatch(o, `Sun 08/11`)
	b.match(o, `api t1\s+·\s+3:30\s+·\s+2:00\s+1:15\s+·\s+6:45`)
	csv := strings.Split(b.ok(append([]string{"sheet", "-f", "csv"}, week...)...), "\n")
	if csv[1] != "api,t1,+clientA,0.00,3.50,0.00,2.00,1.25,0.00,6.75" {
		t.Errorf("csv %q", csv[1])
	}
	b.match(b.ok("sheet", "--since", "2026-11-01", "--until", "2026-11-30"), `wk 01/11\s+wk 02/11\s+wk 09/11[\s\S]*one column per week`)
	b.match(b.ok("sheet", "--today"), `No time tracked today`)
	b.fails("--output needs --format", "sheet", "-o", "x.csv")
}

func TestEdit(t *testing.T) {
	b := setup(t)
	for _, s := range [][2]string{{"09:00", "12:00"}, {"13:00", "17:00"}, {"22:00", "23:00"}} {
		b.ok("start", "api", "--at", "2026-11-03 "+s[0])
		b.ok("pause", "--at", "2026-11-03 "+s[1])
	}
	b.ok("add", "api", "30m", "call")
	b.ok("edit", "api", "1", "--start", "9:30")
	b.ok("edit", "api", "3", "--end", "1:15") // before its start: the next day
	s := b.db().Get("api").Sessions
	if got := s[0].Start.Format("02 15:04"); got != "03 09:30" {
		t.Errorf("start %s", got)
	}
	if got := s[2].End.Format("02 15:04"); got != "04 01:15" {
		t.Errorf("end %s", got)
	}
	b.fails("overlap session 2", "edit", "api", "1", "--end", "14:00")
	b.fails("no session 7", "edit", "api", "7", "--delete")
	b.ok("edit", "api", "a1", "--delete")
	b.ok("edit", "api", "2", "--delete")
	if got := b.db().Get("api").Total(b.now, nil); got != 345*time.Minute {
		t.Errorf("total %v", got)
	}
}

func TestForgottenTimer(t *testing.T) {
	b := setup(t)
	b.ok("start", "api", "--at", "13h")
	b.match(b.ok("st"), `⚠ api has been running 13h 00m, since .*Forgot to pause\? tmr pause t1 --at`)
	b.match(b.ok("report"), `⚠ 1 timer running over 12h without a pause`)
	b.match(b.run("start", "web").err, `⚠ api has been running`)
	b.ok("config", "warnAfter", "")
	b.noMatch(b.ok("st"), `⚠`)
}

// Every command prints within the terminal, and the report loses no word.
func TestNarrowTerminalsLoseNothing(t *testing.T) {
	b := setup(t)
	b.ok("config", "threshold", "6h")
	b.ok("new", "Mobile Screens", "conveyor belts and power", "--due", "3d", "+clientA")
	b.ok("start", "Payment Flow", "lanes", "--at", "30m")
	b.ok("start", "Supercalifragilistic task name", "--at", "13h")
	b.cols = 250
	wide := strings.Fields(strings.Map(func(r rune) rune {
		if strings.ContainsRune("│╭╮╰╯─·", r) {
			return ' '
		}
		return r
	}, b.ok("report")))
	for _, cols := range []int{120, 100, 80, 60, 40} {
		b.cols = cols
		for _, args := range [][]string{{"report"}, {"st", "-A"}, {"due"}, {"log", "t1"}, {"sheet"}, {"tag"}, {"history"}, {"config"}, {"help"}, {"help", "report"}} {
			for _, l := range strings.Split(b.ok(args...), "\n") {
				if w := out.Width(l); w > cols {
					t.Errorf("tmr %v at %d columns: %d wide: %s", args, cols, w, l)
				}
			}
		}
		narrow := b.ok("report")
		for _, w := range wide {
			if !strings.Contains(narrow, w) && w != "Supercalifragilistic" {
				t.Errorf("at %d columns the report lost %q", cols, w)
			}
		}
	}
}

// The status is a line per task at any usual width: a second line under each
// would not line up with the column titles.
func TestStatusIsALinePerTask(t *testing.T) {
	b := setup(t)
	b.ok("config", "threshold", "6h")
	for _, n := range []string{"CB rich", "CB markdown-it"} {
		b.ok("start", n, "a long description of it", "+cb", "--at", "2h", "--due", "2026-11-25 16:00")
	}
	b.ok("pause")
	for cols, want := range map[int]string{
		200: `Session\s+Total\s+Missing\s+Due\s+Left\s+Forecast\s+Tags\s+Description`,
		84:  `Session\s+Total\s+Missing\s+Forecast\s+Tags`,
		60:  `Session\s+Total`,
	} {
		b.cols = cols
		o := b.ok()
		b.match(o, want)
		b.match(o, `CB rich .*\n.*CB markdown-it .*\n│ +│\n`)
	}
}

func TestHelpFitsAScreen(t *testing.T) {
	b := setup(t)
	b.cols = 80
	h := b.ok("--help")
	if n := strings.Count(h, "\n"); n > 45 {
		t.Errorf("help is %d lines", n)
	}
	b.match(h, `resume, up\s+Resume`)
	b.match(b.ok(), `Welcome to tmr`)
	if v := b.ok("--version"); v != "9.9.9\n" {
		t.Errorf("version %q", v)
	}
	for _, c := range Commands {
		if c.Hidden {
			continue
		}
		if h := b.ok(c.Name, "-h"); h != b.ok("help", c.Name) || !strings.Contains(h, c.Summary[:10]) {
			t.Errorf("help of %s", c.Name)
		}
	}
}

// Names, aliases and each command's options must be unambiguous.
func TestCommandTable(t *testing.T) {
	seen := map[string]string{}
	for _, c := range Commands {
		for _, n := range append([]string{c.Name}, c.Aliases...) {
			if seen[n] != "" {
				t.Errorf("%s is both %s and %s", n, seen[n], c.Name)
			}
			seen[n] = c.Name
		}
		opts := map[string]bool{"help": true, "h": true}
		for _, o := range c.Opts {
			if opts[o.Name] || o.Short != "" && opts[o.Short] {
				t.Errorf("%s: --%s is ambiguous", c.Name, o.Name)
			}
			opts[o.Name] = true
			if o.Short != "" {
				opts[o.Short] = true
			}
		}
	}
	if len(configHelp) != len(model.ConfigKeys) {
		t.Error("configHelp does not explain every setting")
	}
}

func TestCompletion(t *testing.T) {
	b := setup(t)
	b.ok("new", "Deep Work")
	for _, s := range Shells {
		b.match(b.ok("completion", s), `tmr _complete`)
	}
	b.fails("Unsupported shell", "completion", "tcsh")
	b.match(b.ok("_complete", "args", "start"), `^Deep Work\n$`)
	b.match(b.ok("_complete", "args", "config"), `threshold\n`)
	b.match(b.ok("_complete", "options", "r"), `--since:From\\: today`)
	b.match(b.ok("_complete", "commands"), `(?m)^start:Start a task`)
	b.noMatch(b.ok("_complete", "names"), `_complete`)
}

func TestDoctor(t *testing.T) {
	b := setup(t)
	b.match(b.ok("doctor"), `not there yet`)
	b.ok("start", "api")
	o := b.ok("doctor")
	b.match(o, `✓ readable: 1 task`)
	b.match(o, `✓ only you can read it`)
	b.match(o, `Lock\s+✓ free`)
	if err := os.WriteFile(b.store.DBPath(), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := b.run("doctor")
	if r.code != ExitError {
		t.Errorf("exit %d for a damaged file", r.code)
	}
	b.match(r.out, `✗ .*not valid JSON`)
	b.fails(`not valid JSON[\s\S]*tmr undo`, "report")
}

func TestColour(t *testing.T) {
	b := setup(t)
	b.ok("start", "api")
	b.noMatch(b.ok("report"), `\x1b`)
	b.match(b.ok("report", "--color"), `\x1b\[`)
	b.ok("config", "color", "always")
	b.match(b.ok("report"), `\x1b\[`)
	b.noMatch(b.ok("report", "--no-color"), `\x1b`)
	for _, theme := range []string{"light", "colorblind", "mono", ""} {
		b.ok("config", "theme", theme)
		b.ok("report")
	}
	b.ok("config", "cards", "filled")
	b.ok("report")
	b.ok("config", "cards", "bordered")
	b.ok("report", "--no-color")
}

// Data written by every old release reads, and undo gives the file back byte
// for byte.
func TestOldDataFiles(t *testing.T) {
	files, _ := filepath.Glob("../store/testdata/db-*.json")
	if len(files) < 4 {
		t.Fatal("fixtures missing")
	}
	for _, f := range files {
		b := setup(t)
		original, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(b.store.DBPath(), original, 0o600); err != nil {
			t.Fatal(err)
		}
		var rows []struct{ Key, Status string }
		b.json(&rows, "export")
		got := map[string]string{}
		for _, r := range rows {
			got[r.Key] = r.Status
		}
		want := map[string]string{"Database Task": "paused", "Git Task": "idle", "Redis Task": "finished", "Running Task": "running"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", f, got)
		}
		for _, args := range [][]string{{"report"}, {"st", "-A"}, {"log", "Database Task"}, {"due"}, {"export", "-f", "csv"}, {"export", "-f", "md"}, {"doctor"}} {
			b.ok(args...)
		}
		b.ok("add", "Git Task", "1m")
		b.ok("undo")
		if back, _ := os.ReadFile(b.store.DBPath()); string(back) != string(original) {
			t.Errorf("%s: undo did not restore the file", f)
		}
	}
}
