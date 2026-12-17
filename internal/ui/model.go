// Package ui is tmr ui, the full-screen app: what runs now, the report, the
// timesheet, the deadlines, and explanations of them all.
//
// It only reads the data. To change it, it runs tmr's own commands through
// Options.Do, so a key and the command typed in a shell do exactly the same:
// the same checks, the same lock, the same undo history.
package ui

import (
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/learn"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// The views.
const (
	tabNow = iota
	tabReport
	tabSheet
	tabDue
	tabLearn
)

// TabNames are the views' names for --tab, in order.
var TabNames = []string{"now", "report", "sheet", "deadlines", "learn"}

var tabs = []chrome.Tab{{Name: "Now"}, {Name: "Report"}, {Name: "Timesheet", Short: "Sheet"}, {Name: "Deadlines", Short: "Due"}, {Name: "Learn"}}

// Options are what the app opens with.
type Options struct {
	Version string
	Store   store.Store
	// Do runs a tmr command and returns what it prints, to stdout and stderr.
	Do       func(args ...string) (out, notes string, err error)
	Now      func() time.Time
	Demo     bool
	Tab      string
	All      bool // Now: idle and finished tasks too
	Pattern  string
	Statuses []string
	Range    track.RangeFlags // the report's and timesheet's period
	Sort     string
	ByTag    bool
	Task     int // open this task's details
}

// toastTime is how long the outcome of a key stays in the footer.
const toastTime = 5 * time.Second

// prompt is text being typed in the footer.
type prompt struct {
	label string
	input textinput.Model
	// enter is the command to run with the text; nil args run nothing.
	enter func(text string) []string
	// change follows the text as it is typed; cancel undoes it.
	change func(m *Model, text string)
	cancel func(m *Model)
}

// question is something to confirm, and the command it runs.
type question struct {
	msg  string
	args []string
}

// Model is the app.
type Model struct {
	o       Options
	w, h    int
	now     time.Time
	db      *model.DB
	odd     map[int]bool // tasks whose name clean changed, by id
	loadErr error
	seen    fileState

	tab     int
	help    bool
	helpOff int
	learn   viewport.Model

	all      bool
	pattern  string
	statuses []string
	periods  []track.RangeFlags
	period   int
	sort     string
	byTag    bool
	month    bool // the timesheet shows a month, by week
	back     int  // how many weeks or months ago
	custom   bool // the timesheet shows Options.Range

	// The rows of the view, worked out by sync after every message so that
	// drawing, keys and clicks agree on them.
	plan    map[*model.Task]*model.Forecast
	rng     *model.Range
	tasks   []*model.Task
	groups  []track.TagGroup
	total   time.Duration
	sheet   *track.Sheet
	entries []track.Entry
	cur     [5]widget.Cursor
	sel     [5]int // the selected task's id, so the cursor follows it
	detail  int    // the id of the task whose details are open, or 0
	dcur    widget.Cursor

	prompt   *prompt
	question *question
	toast    string
	toastBad bool
	toastEnd time.Time
	busy     bool // a command is running
}

type fileState struct {
	mod  time.Time
	size int64
}

type (
	tickMsg   time.Time
	loadedMsg struct {
		db   *model.DB
		err  error
		seen fileState
	}
	doneMsg struct {
		args       []string
		out, notes string
		err        error
	}
)

// New is the app, before its first load.
func New(o Options) Model {
	if o.Now == nil {
		o.Now = time.Now
	}
	m := Model{o: o, now: o.Now(), all: o.All, pattern: o.Pattern, statuses: o.Statuses, sort: o.Sort, byTag: o.ByTag, detail: o.Task,
		learn: viewport.New(0, 0), periods: []track.RangeFlags{{}, {Today: true}, {Week: true}, {Month: true}}}
	m.tab = max(0, slices.Index(TabNames, o.Tab))
	if o.Range.Any() {
		if m.period = slices.Index(m.periods, o.Range); m.period < 0 {
			m.periods = append(m.periods, o.Range)
			m.period = len(m.periods) - 1
		}
		m.custom = m.tab == tabSheet
	}
	return m
}

func stat(s store.Store) fileState {
	fi, err := os.Stat(s.DBPath())
	if err != nil {
		return fileState{}
	}
	return fileState{fi.ModTime(), fi.Size()}
}

func (m Model) load() tea.Cmd {
	s := m.o.Store
	return func() tea.Msg {
		seen := stat(s) // before reading: a change in between is read again
		db, err := s.Load()
		return loadedMsg{db, err, seen}
	}
}

// clean makes the text in db safe to draw: control characters, which could
// move the cursor or break a line, become spaces. The app never writes db, so
// the file keeps them. It returns the tasks whose name changed, by id.
func clean(db *model.DB) map[int]bool {
	fix := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
				return ' '
			}
			return r
		}, s)
	}
	odd := map[int]bool{}
	for _, t := range db.Tasks {
		if k := fix(t.Key); k != t.Key {
			t.Key, odd[t.ID] = k, true
		}
		t.Description = fix(t.Description)
		for i := range t.Adjustments {
			t.Adjustments[i].Note = fix(t.Adjustments[i].Note)
		}
	}
	return odd
}

func tick() tea.Cmd {
	return tea.Every(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Init loads the data and starts the clock.
func (m Model) Init() tea.Cmd { return tea.Batch(m.load(), tick()) }

// do runs a tmr command. Commands run one at a time.
func (m *Model) do(args ...string) tea.Cmd {
	if m.busy || len(args) == 0 {
		return nil
	}
	m.busy = true
	run := m.o.Do
	return func() tea.Msg {
		out, notes, err := run(args...)
		return doneMsg{args, out, notes, err}
	}
}

func (m *Model) say(msg string, bad bool) {
	m.toast, m.toastBad, m.toastEnd = msg, bad, m.now.Add(toastTime)
}

// Update handles a message.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	m.sync()
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.layoutLearn()
	case tickMsg:
		m.now = m.o.Now()
		if m.toast != "" && m.now.After(m.toastEnd) {
			m.toast = ""
		}
		if stat(m.o.Store) != m.seen {
			return tea.Batch(tick(), m.load())
		}
		return tick()
	case loadedMsg:
		m.seen, m.loadErr = msg.seen, msg.err
		if msg.err == nil {
			m.db, m.odd = msg.db, clean(msg.db)
			m.now = m.o.Now()
		}
	case doneMsg:
		m.done(msg)
		return m.load()
	case tea.KeyMsg:
		return m.key(msg)
	case tea.MouseMsg:
		return m.mouse(msg)
	}
	return nil
}

// done says in the footer how a command went.
func (m *Model) done(msg doneMsg) {
	m.busy = false
	m.now = m.o.Now()
	if msg.err != nil {
		first, _, _ := strings.Cut(msg.err.Error(), "\n")
		m.say(squeeze(first), true)
		return
	}
	lines := strings.Split(strings.TrimSpace(msg.out), "\n")
	m.say(squeeze(lines[0]), false)
	if verb := map[string]string{"pause": "Paused", "resume": "Resumed"}[msg.args[0]]; verb != "" && len(lines) > 1 {
		m.say(verb+" "+track.Count(len(lines), "task"), false)
	}
}

// squeeze is a printed line as one footer message: no colours or padding.
func squeeze(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), " ") }

// sync works out the rows of the view and puts the cursor back on the task it
// was on, after the data, the time, the view or its filters changed.
func (m *Model) sync() {
	if m.db == nil {
		return
	}
	m.plan = track.Plan(m.db, m.now)
	m.tasks, m.groups, m.sheet, m.entries, m.rng, m.total = nil, nil, nil, nil, nil, 0
	f := track.Filter{Pattern: m.pattern}
	n := 0
	switch m.tab {
	case tabNow:
		f.Statuses = []string{model.Running, model.Paused}
		if m.all {
			f.Statuses = nil
		}
		m.tasks, _ = track.Select(m.db, m.now, f)
		model.SortStatus(m.tasks, m.now)
	case tabReport:
		f.Statuses, f.Sort = m.statuses, m.sort
		f.Range, _ = track.ParseRange(m.periods[m.period], m.now, m.db.Config.DateFormat)
		m.rng = f.Range
		m.tasks, _ = track.Select(m.db, m.now, f)
		round, _ := when.ParseDuration(m.db.Config.Round)
		m.groups, m.total = track.ByTag(m.tasks, m.now, m.rng, round)
		n = len(m.groups)
	case tabSheet:
		f.Range = m.sheetRange()
		f.Statuses = m.statuses
		m.sheet, _ = track.MakeSheet(m.db, m.now, f, m.byTag)
		if m.sheet != nil {
			n = len(m.sheet.Rows)
			if !m.byTag {
				for _, r := range m.sheet.Rows {
					m.tasks = append(m.tasks, r.Task)
				}
			}
		}
	case tabDue:
		match, err := track.Matcher(m.pattern)
		for _, t := range track.Planned(m.db, m.plan) {
			if err != nil || match(t) {
				m.tasks = append(m.tasks, t)
			}
		}
	}
	grouped := m.byTag && (m.tab == tabReport || m.tab == tabSheet)
	c := &m.cur[m.tab]
	if !grouped {
		n = len(m.tasks)
		if i := slices.IndexFunc(m.tasks, func(t *model.Task) bool { return t.ID == m.sel[m.tab] }); i >= 0 {
			c.Pos = i
		}
	}
	c.Pos = max(0, min(c.Pos, n-1))
	c.Scroll(n, m.listRows())
	if m.tab == tabSheet && n > 1 && c.Pos == n-1 {
		c.Offset = max(c.Offset, n+1-m.listRows()) // the totals are below the last row
	}
	if !grouped && n > 0 {
		m.sel[m.tab] = m.tasks[c.Pos].ID
	}
	if grouped {
		m.tasks = nil // its rows are tags: there is no task to act on
	}
	if t := m.db.ByID(m.detail); m.detail != 0 && t != nil {
		m.entries = track.Entries(t)
		slices.Reverse(m.entries)
		m.dcur.Pos = max(0, min(m.dcur.Pos, len(m.entries)-1))
		m.dcur.Scroll(len(m.entries), m.detailRows())
	} else {
		m.detail = 0
	}
}

// rows is how many rows the list of the view has.
func (m *Model) rows() int {
	switch {
	case m.detail != 0:
		return len(m.entries)
	case m.byTag && m.tab == tabReport:
		return len(m.groups)
	case m.tab == tabSheet && m.sheet != nil:
		return len(m.sheet.Rows)
	}
	return len(m.tasks)
}

// task is the task keys act on: the open one, else the selected one; or nil.
func (m *Model) task() *model.Task {
	if m.db == nil {
		return nil
	}
	if m.detail != 0 {
		return m.db.ByID(m.detail)
	}
	if c := m.cur[m.tab].Pos; c < len(m.tasks) {
		return m.tasks[c]
	}
	return nil
}

// sheetRange is the week or month the timesheet shows.
func (m *Model) sheetRange() *model.Range {
	format := m.db.Config.DateFormat
	if m.custom {
		if r, err := track.ParseRange(m.o.Range, m.now, format); err == nil && r != nil {
			return r
		}
	}
	unit := "week"
	if m.month {
		unit = "month"
	}
	first, _ := when.ParseDay(unit, m.now, format)
	var from, to time.Time
	if m.month {
		from = time.Date(first.Year(), first.Month()-time.Month(m.back), 1, 0, 0, 0, 0, first.Location())
		to = time.Date(from.Year(), from.Month()+1, 1, 0, 0, 0, 0, from.Location())
		return &model.Range{From: from, To: to, Label: from.Format("January 2006")}
	}
	from = when.AddDays(first, -7*m.back)
	to = when.AddDays(from, 7)
	return &model.Range{From: from, To: to, Label: when.Date(from, format, false) + " to " + when.Date(when.AddDays(to, -1), format, false)}
}

func (m *Model) layoutLearn() {
	bw, bh := chrome.BodySize(m.w, m.h)
	m.learn.Width, m.learn.Height = widget.CardInner(bw), widget.CardBody(bh)
	m.learn.SetContent(learn.Render(learnIntro, topics, max(8, m.learn.Width)))
}

func nextTheme() string {
	names := style.Names()
	next := names[(slices.Index(names, style.Current())+1)%len(names)]
	_ = style.Set(next)
	return next
}
