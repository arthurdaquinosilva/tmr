package ui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/tmr/internal/cli"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/ui"
	"github.com/arthurdaquinosilva/tuikit/ansisvg"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/frametest"
	"github.com/arthurdaquinosilva/tuikit/style"
)

// app drives the app on a data folder of its own, with the real commands, at
// a time tests move: Thursday 26 November 2026, 15:24:07.
type app struct {
	t     testing.TB
	m     ui.Model
	store store.Store
	now   *time.Time
	w, h  int
}

func open(t testing.TB, db *model.DB, w, h int, o ui.Options) *app {
	t.Helper()
	now := time.Date(2026, 11, 26, 15, 24, 7, 0, time.Local)
	a := &app{t: t, store: store.Store{Dir: t.TempDir()}, now: &now, w: w, h: h}
	if db == nil {
		db = ui.DemoDB(now)
	}
	if err := a.store.Save(db, ""); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return now }
	o.Store, o.Now, o.Version = a.store, clock, "v9.9.9"
	o.Do = cli.Doer(cli.Env{Now: clock, Store: a.store, LockTimeout: time.Second, Rows: func() int { return 0 }, Stdin: strings.NewReader("")})
	a.m = ui.New(o)
	a.send(tea.WindowSizeMsg{Width: w, Height: h})
	a.m = a.m.Reload()
	return a
}

// send delivers a message, and what the command it starts answers.
func (a *app) send(msg tea.Msg) {
	for msg != nil {
		next, cmd := a.m.Update(msg)
		a.m = next.(ui.Model)
		if cmd == nil {
			return
		}
		if msg = cmd(); fmt.Sprintf("%T", msg) == "cursor.BlinkMsg" || fmt.Sprintf("%T", msg) == "tea.QuitMsg" {
			return
		}
	}
}

var special = map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "up": tea.KeyUp, "down": tea.KeyDown,
	"ctrl+r": tea.KeyCtrlR, "ctrl+u": tea.KeyCtrlU, "backspace": tea.KeyBackspace}

// press presses keys; "space" is the space bar.
func (a *app) press(keys ...string) *app {
	for _, k := range keys {
		switch kt, ok := special[k]; {
		case ok:
			a.send(tea.KeyMsg{Type: kt})
		case k == "space":
			a.send(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		default:
			a.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
	}
	return a
}

// answer clears the open prompt, types text and presses enter.
func (a *app) answer(text string) *app {
	a.press("ctrl+u")
	for _, r := range text {
		if r == ' ' {
			a.press("space")
		} else {
			a.press(string(r))
		}
	}
	return a.press("enter")
}

func (a *app) text() string { return ansi.Strip(a.m.View()) }

func (a *app) shows(want ...string) {
	a.t.Helper()
	for _, w := range want {
		if !strings.Contains(a.text(), w) {
			a.t.Errorf("%q is not on screen:\n%s", w, a.text())
		}
	}
}

func (a *app) db() *model.DB {
	a.t.Helper()
	db, err := a.store.Load()
	if err != nil {
		a.t.Fatal(err)
	}
	return db
}

func (a *app) status(key, want string) {
	a.t.Helper()
	if t := a.db().Get(key); t == nil || t.Status() != want {
		a.t.Errorf("%s is %v, want %s (said %q)", key, t, want, a.m.Toast())
	}
}

// screens are the states worth drawing: what to press to get to each.
var screens = map[string]string{
	"now": "1", "now-all": "1 a", "report": "2", "report-week": "2 r r", "report-tags": "2 b", "report-today": "2 r o o",
	"sheet": "3", "sheet-tags": "3 b", "sheet-month": "3 v", "sheet-before": "3 [", "sheet-empty": "3 [ [ [ [",
	"deadlines": "4", "learn": "5", "learn-end": "5 G", "help": "?", "help-end": "? G",
	"detail": "1 enter", "detail-entry": "1 enter down down", "prompt": "1 n", "question": "1 D", "filter": "2 / A P I", "nothing": "2 / z z z enter",
}

func eachLook(t *testing.T, f func(look string)) {
	for _, theme := range style.Names() {
		frametest.WithTheme(t, theme, termenv.TrueColor)
		for _, cards := range style.CardStyles() {
			frametest.WithCards(t, cards)
			f(theme + "/" + cards)
		}
	}
}

func busyDB(now time.Time) *model.DB {
	db := ui.DemoDB(now)
	for i := range 40 {
		task := model.NewTask(fmt.Sprintf("Task number %d with a rather long name, 日本語 and more", i), now.Add(-time.Hour))
		task.Tags = []string{"a-long-tag-name", "another-one", "and-a-third"}
		task.Description = strings.Repeat("words ", 30)
		task.Sessions = []model.Session{{Start: now.Add(-time.Duration(i+1) * time.Hour)}}
		task.Due = now.Add(time.Duration(i-5) * 7 * time.Hour)
		task.Estimate = time.Duration(i+1) * time.Hour
		db.Add(task)
	}
	return db
}

func TestEveryViewFillsEverySize(t *testing.T) {
	now := time.Date(2026, 11, 26, 15, 24, 7, 0, time.Local)
	data := map[string]*model.DB{"demo": ui.DemoDB(now), "empty": model.New(), "busy": busyDB(now)}
	eachLook(t, func(look string) {
		for kind, db := range data {
			for _, size := range append([][2]int{{100, 24}, {141, 30}, {142, 40}}, frametest.Sizes...) {
				base := open(t, db, size[0], size[1], ui.Options{})
				for name, keys := range screens {
					a := *base // none of them changes the data
					a.press(strings.Fields(keys)...)
					frame := a.m.View()
					id := fmt.Sprintf("%s/%s/%s/%dx%d", name, kind, look, size[0], size[1])
					frametest.Check(t, id, frame, size[0], size[1])
					if strings.HasPrefix(look, "mono") {
						frametest.NoColour(t, id, frame)
					}
				}
			}
		}
	})
}

func TestStartPauseFinish(t *testing.T) {
	a := open(t, nil, 120, 36, ui.Options{})
	a.status("Checkout API", model.Running)
	a.shows("00:47:12", "● 1 running")
	a.press("space")
	a.status("Checkout API", model.Paused)
	a.shows("Paused Checkout API")
	a.press("space") // the cursor stayed on it
	a.status("Checkout API", model.Running)
	a.press("down", "s")
	a.status("Checkout API", model.Paused)
	a.status("Design review", model.Running)
	a.press("f")
	a.status("Design review", model.Finished)
	a.press("u")
	a.status("Design review", model.Running)
	a.press("ctrl+r")
	a.status("Design review", model.Finished)
	h := a.store.ReadHistory()
	if got := h.Undo[len(h.Undo)-1].Command; got != `tmr finish "Design review"` {
		t.Errorf("history says %q", got)
	}
}

func TestPauseAllAndResume(t *testing.T) {
	a := open(t, nil, 120, 36, ui.Options{})
	a.press("a", "G", "space", "P")
	if n := len(a.db().ByStatus(model.Running)); n != 0 {
		t.Errorf("%d still running", n)
	}
	a.shows("Paused 2 tasks")
	a.press("P")
	if n := len(a.db().ByStatus(model.Running)); n != 2 {
		t.Errorf("%d resumed, want 2", n)
	}
}

func TestPrompts(t *testing.T) {
	a := open(t, nil, 120, 36, ui.Options{})
	a.press("n").answer("Fix the docs +acme")
	task := a.db().Get("Fix the docs")
	if task == nil || task.Status() != model.Running || !task.HasTag("acme") {
		t.Fatalf("new task: %+v (%s)", task, a.m.Toast())
	}
	get := func() *model.Task { return a.db().Get("Fix the docs") }
	a.press("/").answer("docs")
	if a.press("enter"); a.m.Detail() != task.ID {
		t.Fatalf("enter opened task %d", a.m.Detail())
	}
	a.press("e").answer("-v and --help")
	if get().Description != "-v and --help" {
		t.Errorf("description %q (%s)", get().Description, a.m.Toast())
	}
	a.press("#").answer("+docs billable")
	if got := strings.Join(get().Tags, ","); got != "docs,billable" {
		t.Errorf("tags %s", got)
	}
	a.press("+").answer("1h30m forgot to start")
	if adj := get().Adjustments; len(adj) != 1 || adj[0].D != 90*time.Minute || adj[0].Note != "forgot to start" {
		t.Errorf("adjustments %+v", adj)
	}
	a.press("-").answer("30m")
	a.press("d").answer("tomorrow 18:00")
	if got := get().Due.Format("02 15:04"); got != "27 18:00" {
		t.Errorf("due %s", got)
	}
	a.press("t").answer("4h")
	if get().Estimate != 4*time.Hour {
		t.Errorf("target %v", get().Estimate)
	}
	a.press("d").answer("")
	if !get().Due.IsZero() {
		t.Error("an empty deadline did not clear it")
	}
	before := len(a.store.ReadHistory().Undo)
	a.press("t", "enter", "e", "esc", "R", "enter", "#", "enter") // nothing changed: nothing to undo
	if n := len(a.store.ReadHistory().Undo); n != before {
		t.Errorf("%d changes for prompts left as they were", n-before)
	}
	a.press("d").answer("banana")
	if !strings.Contains(a.m.Toast(), "banana") {
		t.Errorf("a bad deadline says %q", a.m.Toast())
	}
	a.press("R").answer("Docs")
	if a.db().Get("Docs") == nil {
		t.Error("not renamed")
	}
}

func TestEditEntries(t *testing.T) {
	a := open(t, nil, 120, 36, ui.Options{})
	a.press("enter") // Checkout API; its latest session is the running one
	a.press("<").answer("14:00")
	s := a.db().Get("Checkout API").Sessions
	if got := s[len(s)-1].Start.Format("15:04"); got != "14:00" {
		t.Errorf("start %s (%s)", got, a.m.Toast())
	}
	a.press(">").answer("15m ago")
	a.status("Checkout API", model.Paused)
	a.press("down", "D")
	a.shows("Delete session 4 of Checkout API?")
	a.press("n")
	if n := len(a.db().Get("Checkout API").Sessions); n != len(s) {
		t.Error("n deleted it")
	}
	a.press("D", "y")
	if n := len(a.db().Get("Checkout API").Sessions); n != len(s)-1 {
		t.Errorf("%d sessions", n)
	}
	a.press("p")
	a.shows("is not running")
	a.press("esc")
	if a.m.Detail() != 0 {
		t.Error("esc did not go back")
	}
}

func TestPauseAtAndCancelAndDelete(t *testing.T) {
	a := open(t, nil, 120, 36, ui.Options{})
	a.press("p").answer("15:00")
	s := a.db().Get("Checkout API").Sessions
	if got := s[len(s)-1].End.Format("15:04"); got != "15:00" {
		t.Errorf("paused at %s (%s)", got, a.m.Toast())
	}
	a.press("space", "c", "y")
	if n := len(a.db().Get("Checkout API").Sessions); n != len(s) {
		t.Errorf("%d sessions after throwing one away, want %d", n, len(s))
	}
	a.press("D", "esc")
	a.press("D", "y")
	if a.db().Get("Checkout API") != nil {
		t.Error("not deleted")
	}
	a.press("u")
	a.status("Checkout API", model.Paused)
}

func TestOddNames(t *testing.T) {
	db := model.New()
	now := time.Date(2026, 11, 26, 15, 0, 0, 0, time.Local)
	for _, k := range []string{"-rf", `say "hi" $(x)`, "a;b|c", "esc\x1b[2Jape\nd"} {
		db.Add(model.NewTask(k, now))
	}
	a := open(t, db, 120, 36, ui.Options{All: true})
	if frame := a.m.View(); strings.Contains(frame, "\x1b[2J") {
		t.Error("a task's name reached the terminal raw")
	}
	frametest.Check(t, "odd names", a.m.View(), 120, 36)
	for range 4 {
		a.press("G", "space") // idle tasks sort last, so the next one is there
	}
	if n := len(a.db().ByStatus(model.Running)); n != 4 {
		t.Errorf("%d running, want 4: %s", n, a.m.Toast())
	}
	a.press("g", "D", "y", "D", "y", "D", "y", "D", "y")
	if n := len(a.db().Tasks); n != 0 {
		t.Errorf("%d left: %s", n, a.m.Toast())
	}
}

func TestSeesChangesFromOutside(t *testing.T) {
	a := open(t, nil, 120, 36, ui.Options{})
	db := a.db()
	db.Add(model.NewTask("From a shell", *a.now)).Sessions = []model.Session{{Start: a.now.Add(-time.Minute)}}
	if err := a.store.Save(db, "tmr start"); err != nil {
		t.Fatal(err)
	}
	a.m = a.m.Reload()
	a.shows("From a shell", "● 2 running")
	*a.now = a.now.Add(time.Second)
	a.m = a.m.Tick()
	a.shows("00:47:13")

	// A damaged file keeps the last data on screen, and says so.
	if err := os.WriteFile(a.store.DBPath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.m = a.m.Reload()
	a.shows("cannot read the data", "From a shell")
}

func TestFilterAndReport(t *testing.T) {
	a := open(t, nil, 160, 48, ui.Options{})
	a.press("2", "/").answer("+globex")
	a.shows("Login bug", "filter +globex", "on 1 task")
	a.press("esc")
	a.shows("on 7 tasks")
	a.press("b")
	a.shows("+acme", "+internal", "Share")
	a.press("enter") // into the first tag
	a.shows("filter +")
	a.press("/", "x", "esc") // esc puts the filter back
	a.shows("filter +")
}

func TestOpensOnWhatWasAsked(t *testing.T) {
	a := open(t, nil, 160, 48, ui.Options{Tab: "report", Pattern: "+acme", Statuses: []string{"finished"}})
	a.shows("Invoice template", "filter +acme", "on 1 task")
	a = open(t, nil, 160, 48, ui.Options{Tab: "now", Task: 1})
	a.shows("Sessions", "idempotent payment retries")
}

func TestMouse(t *testing.T) {
	a := open(t, nil, 120, 36, ui.Options{})
	before, _, _ := strings.Cut(strings.Split(a.text(), "\n")[chrome.TabRow], "Deadlines")
	x := ansi.StringWidth(before)
	a.send(tea.MouseMsg{X: x, Y: chrome.TabRow, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	a.shows("earliest first")
	a.press("1")
	eachLook(t, func(look string) {
		a := open(t, nil, 120, 36, ui.Options{All: true})
		for y, l := range strings.Split(a.text(), "\n") {
			if strings.Contains(l, "Search index") && y > 12 {
				a.send(tea.MouseMsg{X: 10, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
				a.press("D")
				if !strings.Contains(a.text(), "Delete Search index") {
					t.Errorf("%s: a click on row %d selected something else", look, y)
				}
				return
			}
		}
		t.Errorf("%s: Search index is not listed", look)
	})
}

// Every key the help lists does something or asks something, and is in it.
func TestHelpListsTheKeys(t *testing.T) {
	all := strings.Join(ui.HelpKeys(), " ")
	for _, k := range []string{"space", "s", "p", "P", "f", "c", "n", "e", "R", "#", "+", "-", "d", "t", "D", "u", "ctrl+r", "<", ">", "/", "a", "r", "o", "b", "[", "]", "0", "v", "T", "?", "q"} {
		if !strings.Contains(" "+all+" ", " "+k+" ") {
			t.Errorf("help does not list %s", k)
		}
	}
}

// TestScreenshots writes docs/*.svg when TMR_SCREENSHOTS names a directory
// (make screenshots), and TestDumpFrames prints every view (make frames).
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("TMR_SCREENSHOTS")
	if dir == "" {
		t.Skip("set TMR_SCREENSHOTS=dir to write screenshots")
	}
	frametest.WithTheme(t, "dark", termenv.TrueColor)
	for _, s := range []struct{ file, title, keys string }{
		{"now", "tmr ui: the timers running now", "1 a"},
		{"report", "tmr ui: the report of the week", "2 r r"},
		{"sheet", "tmr ui: the timesheet", "3"},
		{"deadlines", "tmr ui: what fits before its deadline", "4"},
		{"detail", "tmr ui: a task and its sessions", "1 enter"},
		{"learn", "tmr ui: learn", "5"},
	} {
		a := open(t, nil, 150, 42, ui.Options{})
		svg := ansisvg.Render(a.press(strings.Fields(s.keys)...).m.View(), ansisvg.Options{Title: s.title})
		path := filepath.Join(dir, s.file+".svg")
		if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Log("wrote", path)
	}
}

func TestDumpFrames(t *testing.T) {
	if os.Getenv(frametest.DumpEnv) == "" {
		t.Skip("set " + frametest.DumpEnv + "=1 to print every view")
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	for _, size := range [][2]int{{70, 20}, {110, 32}, {160, 44}} {
		for name, keys := range screens {
			if only := os.Getenv("ONLY"); only != "" && only != name {
				continue
			}
			a := open(t, nil, size[0], size[1], ui.Options{})
			a.press(strings.Fields(keys)...)
			fmt.Printf("── %s %dx%d\n%s\n", name, size[0], size[1], a.text())
		}
	}
}
