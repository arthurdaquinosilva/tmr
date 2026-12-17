package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// name is how commands name a task: as in the history, by its name, unless
// that would read as an option or is not shown as it is.
func (m *Model) name(t *model.Task) string {
	if strings.HasPrefix(t.Key, "-") || m.odd[t.ID] {
		return t.Ref()
	}
	return t.Key
}

// with is a command whose last words are free text, which may start with "-".
func with(cmd []string, text ...string) []string {
	if slices.ContainsFunc(text, func(s string) bool { return strings.HasPrefix(s, "-") }) {
		cmd = append(cmd, "--")
	}
	return append(cmd, text...)
}

// ask opens a prompt in the footer.
func (m *Model) ask(label, value, hint string, enter func(string) []string) {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = hint
	in.PlaceholderStyle = style.S.Muted
	in.TextStyle = style.S.Text
	in.SetValue(value)
	in.CursorEnd()
	in.Cursor.SetMode(cursor.CursorStatic)
	in.Focus()
	in.Width = max(10, m.w-layout.Width(label)-34)
	m.toast = ""
	m.prompt = &prompt{label: label, input: in, enter: enter}
}

func (m *Model) promptKey(msg tea.KeyMsg) tea.Cmd {
	p := m.prompt
	switch msg.String() {
	case "esc", "ctrl+c":
		if p.cancel != nil {
			p.cancel(m)
		}
		m.prompt = nil
		return nil
	case "enter":
		m.prompt = nil
		if p.enter == nil {
			return nil
		}
		return m.do(p.enter(strings.TrimSpace(p.input.Value()))...)
	}
	next := *p // the model is a value: never change what an older one points to
	var cmd tea.Cmd
	next.input, cmd = p.input.Update(msg)
	m.prompt = &next
	if next.change != nil {
		next.change(m, next.input.Value())
	}
	return cmd
}

func (m *Model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if m.question != nil {
		q := m.question
		m.question = nil
		if k == "y" || k == "Y" || k == "enter" {
			return m.do(q.args...)
		}
		return nil
	}
	if m.prompt != nil {
		return m.promptKey(msg)
	}
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "?":
		m.help, m.helpOff = !m.help, 0
		return nil
	case "T":
		if !m.busy { // a running command is using the colours
			name := nextTheme()
			m.layoutLearn()
			m.say("theme "+name+" · keep it: tmr config theme "+name, false)
		}
		return nil
	case "tab", "shift+tab", "1", "2", "3", "4", "5":
		var to int
		switch k {
		case "tab":
			to = (m.tab + 1) % len(tabs)
		case "shift+tab":
			to = (m.tab + len(tabs) - 1) % len(tabs)
		default:
			to = int(k[0] - '1')
		}
		m.open(to)
		return nil
	case "esc":
		switch {
		case m.help:
			m.help = false
		case m.detail != 0:
			m.detail = 0
		default:
			m.pattern, m.statuses = "", nil
		}
		return nil
	}
	if m.help || m.tab == tabLearn && m.detail == 0 {
		return m.scrollKey(msg)
	}
	if m.db == nil {
		return nil
	}
	if d, ok := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "pgup": -10, "pgdown": 10, "g": -1 << 20, "home": -1 << 20, "G": 1 << 20, "end": 1 << 20}[k]; ok {
		m.move(d)
		return nil
	}
	if cmd, ok := m.viewKey(k); ok {
		return cmd
	}
	return m.taskKey(k)
}

func (m *Model) open(tab int) {
	m.tab, m.help, m.detail = tab, false, 0
}

// scrollKey scrolls the help or Learn.
func (m *Model) scrollKey(msg tea.KeyMsg) tea.Cmd {
	if !m.help {
		switch msg.String() {
		case "g", "home":
			m.learn.GotoTop()
		case "G", "end":
			m.learn.GotoBottom()
		default:
			var cmd tea.Cmd
			m.learn, cmd = m.learn.Update(msg)
			return cmd
		}
		return nil
	}
	d := map[string]int{"up": -1, "k": -1, "down": 1, "j": 1, "pgup": -10, "pgdown": 10, " ": 10, "g": -1 << 20, "home": -1 << 20, "G": 1 << 20, "end": 1 << 20}[msg.String()]
	m.scrollHelp(d)
	return nil
}

func (m *Model) scrollHelp(d int) {
	bw, bh := chrome.BodySize(m.w, m.h)
	last := max(0, len(chrome.HelpLines(helpGroups, helpNote, bw))-widget.CardBody(bh))
	m.helpOff = max(0, min(last, m.helpOff+d))
}

// move moves the selection by d rows.
func (m *Model) move(d int) {
	n := m.rows()
	if m.detail != 0 {
		m.dcur.Pos = max(0, min(n-1, m.dcur.Pos+d))
		return
	}
	c := &m.cur[m.tab]
	c.Pos = max(0, min(n-1, c.Pos+d))
	m.sel[m.tab] = 0
	if c.Pos < len(m.tasks) {
		m.sel[m.tab] = m.tasks[c.Pos].ID
	}
}

var orders = []string{"status", "recent", "name", "time"}

// viewKey handles the keys that change what is shown; ok is false for others.
func (m *Model) viewKey(k string) (cmd tea.Cmd, ok bool) {
	if m.detail != 0 {
		return nil, false
	}
	switch k {
	case "enter":
		if t := m.task(); t != nil {
			m.detail, m.dcur = t.ID, widget.Cursor{}
		} else if m.byTag && m.tab == tabReport && len(m.groups) > 0 { // into the tag
			if g := m.groups[m.cur[m.tab].Pos]; g.Tag != "" {
				m.pattern, m.byTag = "+"+g.Tag, false
			}
		} else if m.byTag && m.tab == tabSheet && m.sheet != nil && len(m.sheet.Rows) > 0 {
			if r := m.sheet.Rows[m.cur[m.tab].Pos]; r.Tag != "" {
				m.pattern, m.byTag = "+"+r.Tag, false
			}
		}
		return nil, true
	case "/":
		before := m.pattern
		m.ask("Filter", m.pattern, "part of a name, client-* or +tag", nil)
		m.prompt.change = func(m *Model, text string) {
			text = strings.TrimSpace(text)
			if _, err := track.Matcher(text); err == nil || text == "" {
				m.pattern = text
			}
		}
		m.prompt.cancel = func(m *Model) { m.pattern = before }
		return nil, true
	}
	switch {
	case k == "a" && m.tab == tabNow:
		m.all = !m.all
	case k == "r" && m.tab == tabReport:
		m.period = (m.period + 1) % len(m.periods)
	case k == "o" && m.tab == tabReport:
		m.sort = orders[(max(0, slices.Index(orders, m.sort))+1)%len(orders)]
	case k == "b" && (m.tab == tabReport || m.tab == tabSheet):
		m.byTag = !m.byTag
		m.cur[m.tab] = widget.Cursor{}
	case k == "[" && m.tab == tabSheet:
		if !m.custom {
			m.back++
		}
		m.custom = false
	case k == "]" && m.tab == tabSheet:
		m.back, m.custom = max(0, m.back-1), false
	case k == "0" && m.tab == tabSheet:
		m.back, m.custom = 0, false
	case k == "v" && m.tab == tabSheet:
		m.month, m.back, m.custom = !m.month, 0, false
	default:
		return nil, false
	}
	return nil, true
}

// taskKey handles the keys that change the data.
func (m *Model) taskKey(k string) tea.Cmd {
	switch k {
	case "n":
		m.ask("New task", "", "name +tag; it starts at once", func(s string) []string {
			var words, tags []string
			for _, w := range strings.Fields(s) {
				if strings.HasPrefix(w, "+") && len(w) > 1 {
					tags = append(tags, w)
				} else {
					words = append(words, w)
				}
			}
			if len(words) == 0 {
				return nil
			}
			return append(with([]string{"start"}, strings.Join(words, " ")), tags...)
		})
		return nil
	case "P":
		if len(m.db.ByStatus(model.Running)) == 0 {
			return m.do("resume", "--all")
		}
		return m.do("pause")
	case "u":
		return m.do("undo")
	case "ctrl+r":
		return m.do("redo")
	}
	t := m.task()
	if t == nil {
		return nil
	}
	n := m.name(t)
	running := t.Status() == model.Running
	switch k {
	case " ":
		if running {
			return m.do("pause", n)
		}
		return m.do("start", n)
	case "s":
		return m.do("switch", n)
	case "p":
		if !running {
			m.say(t.Key+" is not running", true)
			return nil
		}
		m.ask("Pause "+t.Key+" at", "", "18:00, or 15m for 15 minutes ago", func(s string) []string {
			if s == "" {
				return nil
			}
			return []string{"pause", n, "--at=" + s}
		})
	case "f":
		return m.do("finish", n)
	case "c":
		if !running {
			m.say(t.Key+" is not running", true)
			return nil
		}
		m.question = &question{"Throw away " + t.Key + "'s running session (" + when.Compact(t.Open().Dur(m.now, nil)) + ")?", []string{"cancel", n}}
	case "e":
		m.ask("Describe "+t.Key, t.Description, "", func(s string) []string {
			if s == "" {
				return []string{"desc", n, "--clear"}
			}
			return with([]string{"desc", n}, s)
		})
	case "R":
		m.ask("Rename "+t.Key+" to", t.Key, "", func(s string) []string {
			if s == "" || s == t.Key {
				return nil
			}
			return with([]string{"rename", n}, s)
		})
	case "#":
		m.ask("Tags of "+t.Key, track.Tags(t, true), "clientA billable", func(s string) []string { return retag(t, n, s) })
	case "+", "=", "-":
		cmd, label := "add", "Add to "
		if k == "-" {
			cmd, label = "sub", "Subtract from "
		}
		m.ask(label+t.Key, "", "1h30m and a note", func(s string) []string {
			amount, note, _ := strings.Cut(s, " ")
			if amount == "" {
				return nil
			}
			args := []string{amount}
			if note = strings.TrimSpace(note); note != "" {
				args = append(args, note)
			}
			return with([]string{cmd, n}, args...)
		})
	case "d":
		due := ""
		if !t.Due.IsZero() {
			due = when.Stamp(t.Due, m.db.Config.DateFormat)
		}
		m.ask(t.Key+" is due", due, "fri 18:00, tomorrow, 3d; empty for never", func(s string) []string {
			if s == due {
				return nil
			}
			if s == "" {
				return []string{"due", n, "--clear"}
			}
			return with([]string{"due", n}, s)
		})
	case "t":
		goal := ""
		if t.Estimate > 0 {
			goal = strings.ReplaceAll(track.Short(t.Estimate), " ", "")
		}
		m.ask("Target of "+t.Key, goal, "12h; empty for the threshold", func(s string) []string {
			if s == goal {
				return nil
			}
			if s == "" {
				return []string{"target", n, "--clear"}
			}
			return with([]string{"target", n}, s)
		})
	case "D":
		if m.detail == 0 {
			m.question = &question{"Delete " + t.Key + " and its " + when.Compact(t.Total(m.now, nil)) + "?", with([]string{"delete", "-y"}, n)}
			return nil
		}
		if e, ok := m.entry(); ok {
			what := "session " + e.ref
			if e.Adjust != nil {
				what = "adjustment " + e.ref
			}
			m.question = &question{"Delete " + what + " of " + t.Key + "?", []string{"edit", n, e.ref, "--delete"}}
		}
	case "<", ">":
		e, ok := m.entry()
		if m.detail == 0 || !ok {
			return nil
		}
		if e.Adjust != nil {
			m.say("an adjustment has no start or end: delete it and add another", true)
			return nil
		}
		flag, label, old := "--start=", "starts at", when.Time(e.Session.Start)
		if k == ">" {
			flag, label, old = "--end=", "ends at", ""
			if !e.Session.End.IsZero() {
				old = when.Time(e.Session.End)
			}
		}
		m.ask("Session "+e.ref+" "+label, old, "9:30, or 15m ago", func(s string) []string {
			if s == "" || s == old {
				return nil
			}
			return []string{"edit", n, e.ref, flag + strings.TrimSuffix(s, " ago")}
		})
	}
	return nil
}

// retag is the command that makes a task's tags those in s, or nil when they
// already are.
func retag(t *model.Task, n, s string) []string {
	var want []string
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' }) {
		want = append(want, strings.TrimPrefix(w, "+"))
	}
	switch {
	case slices.Equal(want, t.Tags):
		return nil
	case len(want) == 0:
		return []string{"tag", n, "--clear"}
	}
	return with([]string{"tag", n, "--set"}, want...)
}

// refEntry is an entry of the details with its number in tmr log: 3, or a1.
type refEntry struct {
	track.Entry
	ref string
}

func (m *Model) entry() (refEntry, bool) {
	if m.dcur.Pos >= len(m.entries) {
		return refEntry{}, false
	}
	e := m.entries[m.dcur.Pos]
	ref := strconv.Itoa(e.N)
	if e.Adjust != nil {
		ref = "a" + ref
	}
	return refEntry{e, ref}, true
}

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.prompt != nil || m.question != nil {
		return nil
	}
	wheel := map[tea.MouseButton]int{tea.MouseButtonWheelUp: -1, tea.MouseButtonWheelDown: 1}[msg.Button]
	switch {
	case wheel != 0 && m.help:
		m.scrollHelp(3 * wheel)
	case wheel != 0 && m.tab == tabLearn && m.detail == 0:
		var cmd tea.Cmd
		m.learn, cmd = m.learn.Update(msg)
		return cmd
	case wheel != 0:
		m.move(wheel)
	case msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft:
	case msg.Y == chrome.TabRow || msg.Y == chrome.TabRow+1:
		if i, ok := m.header().TabAt(msg.X, m.w); ok {
			m.open(i)
		}
	case !m.help && m.tab != tabLearn && m.db != nil:
		top, width, rows, cur := m.listAt()
		if r := msg.Y - top; r >= 0 && r < rows && msg.X <= width && cur.Offset+r < m.rows() {
			m.move(cur.Offset + r - cur.Pos)
		}
	}
	return nil
}
