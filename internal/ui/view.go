package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// wide is the body width from which the selected task's details sit beside
// the list.
const wide = 140

var helpNote = []string{"Each change runs a tmr command: tmr history lists them, and u undoes the last."}

// Geometry, shared by drawing, scrolling and clicks.

// topBody is the rows inside the cards above the list, by the height there is.
func (m *Model) topBody() int {
	_, bh := chrome.BodySize(m.w, m.h)
	switch {
	case bh < 20:
		return 1
	case bh < 32:
		return 5
	}
	return 9
}

func (m *Model) topH() int { return m.topBody() + widget.CardChrome }

// listSize is the size of the card with the list, below the top cards.
func (m *Model) listSize() (w, h int) {
	bw, bh := chrome.BodySize(m.w, m.h)
	w, h = bw, bh-m.topH()-layout.GapY
	if bw >= wide && m.tab != tabSheet {
		w = layout.Split(bw, 0.64, 0.36)[0]
	}
	return w, h
}

func (m *Model) listRows() int {
	_, h := m.listSize()
	return max(1, widget.TableRows(h, 0))
}

func (m *Model) detailTop() int {
	_, bh := chrome.BodySize(m.w, m.h)
	return min(14, max(4+widget.CardChrome, bh/2)) // the total, description, dates and plan
}

func (m *Model) detailRows() int {
	_, bh := chrome.BodySize(m.w, m.h)
	return max(1, widget.TableRows(bh-m.detailTop()-layout.GapY, 0))
}

// listAt is where the rows of the list on screen are: the screen row of the
// first, the last column, how many fit, and the cursor.
func (m *Model) listAt() (top, width, rows int, c widget.Cursor) {
	const titles = 1
	if m.detail != 0 {
		return chrome.Top + m.detailTop() + layout.GapY + widget.CardTop + titles, m.w, m.detailRows(), m.dcur
	}
	w, _ := m.listSize()
	return chrome.Top + m.topH() + layout.GapY + widget.CardTop + titles, w, m.listRows(), m.cur[m.tab]
}

// ───────────────────────── frame ─────────────────────────

func (m *Model) header() chrome.Header {
	active := m.tab
	if m.help || m.detail != 0 {
		active = -1
	}
	h := chrome.Header{Logo: out.Logo, Tabs: tabs, Active: active}
	if m.o.Demo {
		h.Status = append(h.Status, style.S.Subtle.Render("demo"))
	}
	if m.db == nil {
		return h
	}
	if d, _ := track.Today(m.db, m.now); d > 0 {
		h.Status = append(h.Status, style.S.Muted.Render("today ")+style.S.Subtle.Render(when.HM(d)))
	}
	if b := track.BehindNote(m.plan); b != "" {
		h.Status = append(h.Status, out.Bad(b))
	}
	state := style.S.Muted.Render("○ nothing running")
	if n := len(m.db.ByStatus(model.Running)); n > 0 {
		state = out.Good(fmt.Sprintf("● %d running", n))
	} else if n := len(m.db.ByStatus(model.Paused)); n > 0 {
		state = out.Warn(fmt.Sprintf("‖ %d paused", n))
	}
	if m.loadErr != nil {
		state = out.Bad("✖ cannot read the data")
	}
	h.Status = append(h.Status, state)
	return h
}

func (m *Model) footer() string {
	switch {
	case m.question != nil:
		return chrome.Question(m.question.msg, m.w)
	case m.prompt != nil:
		return chrome.Prompt(m.prompt.label, m.prompt.input.View(), m.w)
	}
	var hints []string
	add := func(pairs ...string) {
		for i := 0; i < len(pairs); i += 2 {
			hints = append(hints, chrome.Hint(pairs[i], pairs[i+1]))
		}
	}
	switch {
	case m.help:
		add("↑↓", "scroll", "esc", "close")
	case m.detail != 0:
		add("esc", "back", "space", m.toggles(), "< >", "start, end", "D", "delete entry")
	case m.tab == tabLearn:
		add("↑↓", "scroll")
	case m.tab == tabNow:
		add("space", m.toggles(), "n", "new", "f", "finish", "enter", "details")
	case m.tab == tabReport:
		add("r", "period", "o", "order", "b", "by tag", "/", "filter")
	case m.tab == tabSheet:
		add("[ ]", "earlier, later", "v", "month", "b", "by tag")
	case m.tab == tabDue:
		add("d", "deadline", "t", "target", "space", m.toggles())
	}
	if !m.help {
		add("?", "all keys")
	}
	add("q", "quit")
	toast := ""
	if m.toast != "" {
		// It may push out hints, but never "q quit".
		toast = ansi.Truncate(m.toast, max(20, m.w-24), "…")
		if m.toastBad {
			toast = out.Bad(toast)
		} else {
			toast = style.S.Subtle.Render(toast)
		}
	}
	// Short of room, the hints of the view go first, then "? all keys".
	for len(hints) > 1 && layout.Width(strings.Join(hints, "    "))+layout.Width(toast)+6 > m.w {
		at := max(0, len(hints)-3)
		hints = append(hints[:at], hints[at+1:]...)
	}
	return chrome.Footer(hints, toast, m.w)
}

func (m *Model) toggles() string {
	if t := m.task(); t != nil && t.Status() == model.Running {
		return "pause"
	}
	return "start"
}

// View draws the frame.
func (m Model) View() string {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	bw, bh := chrome.BodySize(m.w, m.h)
	var body string
	switch {
	case m.w < chrome.MinWidth || m.h < chrome.MinHeight:
	case m.help:
		body = chrome.HelpScrolled(style.S.Muted.Render("tmr "+strings.TrimPrefix(m.o.Version, "v")), helpGroups, helpNote, bw, bh, m.helpOff)
	case m.tab == tabLearn && m.detail == 0:
		body = widget.Card("Learn", style.S.Muted.Render(format.Percent(m.learn.ScrollPercent()*100)), strings.Split(m.learn.View(), "\n"), bw, bh, true)
	case m.db == nil && m.loadErr != nil:
		var lines []string
		for _, l := range strings.Split(m.loadErr.Error(), "\n") {
			lines = append(lines, out.Wrap(strings.TrimSpace(l), widget.CardInner(bw))...)
		}
		body = widget.Card("Cannot read the data", "", append(lines, "", out.Muted("This view comes back by itself once the file can be read. tmr doctor says more.")), bw, bh, false)
	case m.db == nil:
		body = chrome.Loading(out.Logo, "reading…", bw, bh)
	case m.detail != 0:
		body = m.viewDetail(bw, bh)
	case len(m.db.Tasks) == 0:
		body = m.welcome(bw, bh)
	case m.tab == tabReport:
		body = m.viewReport()
	case m.tab == tabSheet:
		body = m.viewSheet()
	case m.tab == tabDue:
		body = m.viewDue()
	default:
		body = m.viewNow()
	}
	return chrome.Screen{Header: m.header(), Body: body, Footer: m.footer()}.Render(m.w, m.h)
}

func (m *Model) welcome(w, h int) string {
	line := func(key, what string) string {
		return layout.Fit(style.S.Key.Render(key), 8) + style.S.Muted.Render(what)
	}
	return widget.Card("Welcome to tmr", "", []string{
		style.S.Big.Render("Nothing tracked yet"), "",
		line("n", "name a task and start its timer"),
		line("space", "pause it, and start it again"),
		line("5", "learn how tmr counts time"),
		line("?", "every key"), "",
		style.S.Muted.Render("The same from a shell: ") + out.Key(`tmr start "Write report"`),
	}, w, h, true)
}

// page stacks the top cards over the list, with the selected task beside it
// when there is room.
func (m *Model) page(top, list string) string {
	bw, _ := chrome.BodySize(m.w, m.h)
	w, h := m.listSize()
	if w < bw {
		side := bw - w - layout.GapX
		title, info, lines := "Details", "", []string{style.S.Muted.Render("No task selected")}
		if t := m.task(); t != nil {
			title, info = t.Key, out.StatusBadge(t.Status())
			lines = m.about(t, widget.CardInner(side), widget.CardBody(h))
		}
		list = layout.Row(list, widget.Card(title, info, lines, side, h, false))
	}
	return layout.Stack(top, list)
}

// info joins the parts of a card's info, muted, without the empty ones.
func info(parts ...string) string {
	return style.S.Muted.Render(strings.Join(filled(parts), " · "))
}

func filled(parts []string) []string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return kept
}

func (m *Model) filterInfo() string {
	if m.pattern == "" {
		return ""
	}
	return "filter " + m.pattern
}

func (m *Model) emptyText(what string) string {
	if m.pattern != "" {
		return "No " + what + " match " + m.pattern + ". esc clears the filter."
	}
	return ""
}

// ───────────────────────── columns ─────────────────────────

const (
	colRef = iota
	colIcon
	colTask
	colSession
	colTotal
	colAmount
	colMissing
	colDue
	colLeft
	colProgress
	colForecast
	colTags
	colDesc
)

// cell is a task's cell in column id; the report's total covers its period.
func (m *Model) cell(t *model.Task, id, width int) string {
	cfg := m.db.Config
	f := m.plan[t]
	switch id {
	case colRef:
		return out.Muted(t.Ref())
	case colIcon:
		return out.StatusIcon(t.Status())
	case colTask:
		return t.Key
	case colSession:
		if s := t.Open(); s != nil {
			return out.Good(when.Clock(s.Dur(m.now, nil)))
		}
		if len(t.Sessions) == 0 && len(t.Adjustments) == 0 {
			return out.Dash()
		}
		return out.Muted(when.Ago(m.now.Sub(t.LastActivity(m.now))))
	case colTotal:
		return track.Dur(m.taskTotal(t), cfg, t, t.Status() == model.Running)
	case colAmount:
		return track.Money(track.Amount(m.taskTotal(t), cfg.Rate), cfg)
	case colMissing:
		if f != nil && !f.HasTarget {
			return out.Muted("no target")
		}
		return track.Missing(t, cfg, m.now, false)
	case colDue:
		return track.Stamp(t.Due, cfg, false)
	case colLeft:
		return track.Left(f, false)
	case colProgress:
		if f == nil || !f.HasTarget {
			return ""
		}
		return widget.Bar(progress(f), width, barColor(t, f))
	case colForecast:
		if f == nil || !f.HasDue() && t.FinishedAt.IsZero() {
			return out.Dash()
		}
		if v := track.Verdict(f, false); v != "" {
			return v
		}
		return out.Dash()
	case colTags:
		return track.Tags(t, false)
	case colDesc:
		return out.Muted(t.Description)
	}
	return ""
}

func (m *Model) taskTotal(t *model.Task) time.Duration {
	d := t.Total(m.now, m.rng)
	if m.tab == tabReport {
		round, _ := when.ParseDuration(m.db.Config.Round)
		d = when.RoundUp(d, round)
	}
	return d
}

func progress(f *model.Forecast) float64 {
	if f.Target <= 0 {
		return 0
	}
	return widget.Clamp(float64(f.Tracked)/float64(f.Target), 0, 1)
}

// barColor is a progress bar's: the task's status, or red once the target is
// reached, as its total is.
func barColor(t *model.Task, f *model.Forecast) lipgloss.Color {
	if f.Tracked >= f.Target {
		return style.C.Red
	}
	if t.Status() == model.Idle {
		return style.C.Muted
	}
	return out.StatusColor(t.Status())
}

// fitted is the width the widest of the tasks' cells in column id needs,
// from least to most, so a column is no wider than what is in it.
func (m *Model) fitted(id, least, most int) int {
	w := least
	for _, t := range m.tasks {
		w = max(w, layout.Width(m.cell(t, id, least)))
	}
	return min(w, most)
}

// has reports whether column id says something for any task.
func (m *Model) has(id int) bool {
	for _, t := range m.tasks {
		if s := strings.TrimSpace(ansi.Strip(m.cell(t, id, 4))); s != "" && s != "—" {
			return true
		}
	}
	return false
}

// taskList draws the tasks as a card. Columns in optional are left out when
// no task has anything in them.
func (m *Model) taskList(title, info, empty string, cols []widget.Column) string {
	w, h := m.listSize()
	var kept []widget.Column
	for _, c := range cols {
		if c.Prio == 0 || m.has(c.ID) {
			kept = append(kept, c)
		}
	}
	return widget.Table{Columns: kept, Rows: len(m.tasks), Cursor: m.cur[m.tab], Empty: empty,
		Cell: func(i int, c widget.Column, selected bool) string {
			return plain(m.cell(m.tasks[i], c.ID, c.Width), c, selected, func() string {
				if f := m.plan[m.tasks[i]]; c.ID == colProgress && f != nil && f.HasTarget {
					return widget.PlainBar(progress(f), c.Width)
				}
				return ""
			})
		}}.Render(title, info, w, h, true)
}

// plain is a cell as a table wants it: without colours in the selected row,
// which has its own.
func plain(s string, _ widget.Column, selected bool, bar func() string) string {
	if !selected {
		return s
	}
	if b := bar(); b != "" {
		return b
	}
	return ansi.Strip(s)
}

// ───────────────────────── Now ─────────────────────────

func (m *Model) viewNow() string {
	bw, _ := chrome.BodySize(m.w, m.h)
	ws := layout.Split(bw, 0.5, 0.5)
	rows := m.topBody()
	top := layout.Row(m.runningCard(ws[0], rows), m.todayCard(ws[1], rows))
	scope := "running and paused"
	if m.all {
		scope = "every status"
	}
	empty := m.emptyText("tasks")
	if empty == "" {
		empty = "Nothing running or paused. n starts a new task, a shows the idle and finished ones."
	}
	return m.page(top, m.taskList("Tasks", info(m.filterInfo(), scope), empty, []widget.Column{
		{ID: colRef, Width: m.fitted(colRef, 2, 5), Right: true, Prio: 6},
		{ID: colIcon, Width: 1},
		{ID: colTask, Title: "Task", Width: 16, Flex: true},
		{ID: colSession, Title: "Session", Width: m.fitted(colSession, 8, 12), Right: true, Prio: 1},
		{ID: colTotal, Title: "Total", Width: 13, Right: true},
		{ID: colForecast, Title: "Forecast", Width: m.fitted(colForecast, 8, 34), Prio: 4},
		{ID: colTags, Title: "Tags", Width: m.fitted(colTags, 4, 22), Prio: 7},
	}))
}

// runningCard leads with the clock of the timer running; others are below.
func (m *Model) runningCard(w, rows int) string {
	inner := widget.CardInner(w)
	running := m.db.ByStatus(model.Running)
	model.SortStatus(running, m.now)
	if len(running) == 0 {
		lines := []string{style.S.Muted.Render("Nothing running")}
		if rows > 1 {
			lines = append(lines, "", style.S.Muted.Render("space starts the selected task"))
			if n := len(m.db.ByStatus(model.Paused)); n > 0 {
				lines = append(lines, style.S.Muted.Render("P resumes what was paused together"))
			}
		}
		return widget.Card("Running", "", lines, w, rows+widget.CardChrome, false)
	}
	t := running[0]
	s := t.Open()
	lines := []string{layout.Fit(style.S.Big.Render(when.Clock(s.Dur(m.now, nil)))+"  "+t.Key, inner)}
	if rows > 1 {
		since := "since " + track.ClockOrDate(s.Start, m.now, m.db.Config) + " · total " + when.Compact(t.Total(m.now, nil))
		lines = append(lines, style.S.Muted.Render(since))
		if f := m.plan[t]; f != nil && f.HasTarget && rows > 5 {
			lines = append(lines, "", widget.Bar(progress(f), inner, barColor(t, f)))
		}
		lines = append(lines, "")
	}
	if late := track.Forgotten(m.db, m.now); len(late) > 0 && rows > 1 {
		lines = append(lines, out.Warn("⚠ "+late[0].Key+" has run "+when.Span(late[0].Open().Dur(m.now, nil))+" without a pause")+
			style.S.Muted.Render(" · p fixes it"))
	}
	for i, o := range running[1:] {
		if len(lines) == rows-1 && i < len(running)-2 {
			lines = append(lines, style.S.Muted.Render(fmt.Sprintf("and %d more", len(running)-1-i)))
			break
		}
		lines = append(lines, layout.Spread(out.StatusIcon(model.Running)+" "+o.Key, out.Good(when.Clock(o.Open().Dur(m.now, nil))), inner))
	}
	return widget.Card("Running", info(track.Count(len(running), "timer")), lines, w, rows+widget.CardChrome, false)
}

// todayCard leads with today's total, with the days of the week below.
func (m *Model) todayCard(w, rows int) string {
	inner := widget.CardInner(w)
	d, n := track.Today(m.db, m.now)
	monday, _ := when.ParseDay("week", m.now, m.db.Config.DateFormat)
	days := make([]time.Duration, 7)
	var week, most time.Duration
	for i := range days {
		r := &model.Range{From: when.AddDays(monday, i), To: when.AddDays(monday, i+1)}
		for _, t := range m.db.Tasks {
			days[i] += t.Total(m.now, r)
		}
		week += days[i]
		most = max(most, days[i])
	}
	lines := []string{style.S.Big.Render(when.HM(d)) + style.S.Muted.Render("  on "+track.Count(n, "task"))}
	today := int(when.StartOfDay(m.now).Sub(monday).Hours()+12) / 24
	label := func(i int) string {
		name := when.AddDays(monday, i).Format("Mon")
		if i == today {
			return style.S.Bold.Render(name)
		}
		return style.S.Muted.Render(name)
	}
	switch {
	case rows >= 9:
		lines = append(lines, "")
		barW := max(4, inner-14)
		for i, v := range days {
			frac := 0.0
			if most > 0 {
				frac = float64(v) / float64(most)
			}
			text := style.S.Faint.Render("·")
			if v > 0 {
				text = style.S.Subtle.Render(when.HM(v))
			}
			lines = append(lines, label(i)+"  "+widget.Bar(frac, barW, style.C.Accent)+"  "+layout.FitLeft(text, 6))
		}
	case rows > 1:
		var parts []string
		for i, v := range days {
			if v > 0 {
				parts = append(parts, label(i)+" "+style.S.Subtle.Render(when.HM(v)))
			}
		}
		lines = append(lines, "")
		lines = append(lines, out.Flow(parts, 0, inner)...)
	}
	return widget.Card("Today", info("this week "+when.HM(week)), lines, w, rows+widget.CardChrome, false)
}

// ───────────────────────── Report ─────────────────────────

func (m *Model) periodLabel() string {
	if m.rng == nil {
		return "all time"
	}
	return m.rng.Label
}

func (m *Model) viewReport() string {
	bw, _ := chrome.BodySize(m.w, m.h)
	cfg := m.db.Config
	rows := m.topBody()
	inner := widget.CardInner(bw)
	headline := style.S.Big.Render(when.Compact(m.total)) + style.S.Muted.Render("  on "+track.Count(m.count(), "task"))
	if cfg.Rate > 0 {
		headline += style.S.Muted.Render(" · ") + track.Money(track.Amount(m.total, cfg.Rate), cfg) + style.S.Muted.Render(" at "+track.Money(cfg.Rate, cfg)+"/h")
	}
	lines := []string{headline}
	if rows > 1 {
		lines = append(lines, "")
		lines = append(lines, m.shares(inner, rows-2)...)
	}
	var notes []string
	if cfg.Round != "" {
		notes = append(notes, "each task rounded up to "+cfg.Round)
	}
	top := widget.Card("Total", info(append([]string{m.filterInfo(), strings.Join(m.statuses, "/")}, append(notes, m.periodLabel())...)...), lines, bw, rows+widget.CardChrome, false)
	if m.byTag {
		return m.page(top, m.tagList())
	}
	empty := m.emptyText("tasks")
	if empty == "" {
		empty = "No time tracked " + m.periodLabel() + ". r changes the period."
	}
	order := m.sort
	if order == "" {
		order = "status"
	}
	cols := []widget.Column{
		{ID: colRef, Width: m.fitted(colRef, 2, 5), Right: true, Prio: 8},
		{ID: colIcon, Width: 1, Active: order == "status"},
		{ID: colTask, Title: "Task", Width: 16, Flex: true, Active: order == "name"},
		{ID: colTotal, Title: "Duration", Width: 13, Right: true, Active: order == "time"},
		{ID: colMissing, Title: "Missing", Width: m.fitted(colMissing, 8, 18), Right: true, Prio: 4},
		{ID: colDue, Title: "Due", Width: 11, Prio: 5},
		{ID: colForecast, Title: "Forecast", Width: m.fitted(colForecast, 8, 30), Prio: 6},
		{ID: colTags, Title: "Tags", Width: m.fitted(colTags, 4, 22), Prio: 7},
		{ID: colDesc, Title: "Description", Width: m.fitted(colDesc, 11, 36), Prio: 9},
	}
	if cfg.Rate > 0 {
		cols = append(cols[:4], append([]widget.Column{{ID: colAmount, Title: "Amount", Width: m.fitted(colAmount, 8, 14), Right: true, Prio: 3}}, cols[4:]...)...)
	}
	return m.page(top, m.taskList("Report", info("by "+order), empty, cols))
}

// count is how many tasks the report covers, by task or by tag.
func (m *Model) count() int {
	if !m.byTag {
		return len(m.tasks)
	}
	tasks, _ := track.Select(m.db, m.now, track.Filter{Pattern: m.pattern, Statuses: m.statuses, Range: m.rng})
	return len(tasks)
}

// shares is how the total splits by status: a bar, and its legend.
func (m *Model) shares(w, rows int) []string {
	if m.total <= 0 {
		return nil
	}
	tasks, _ := track.Select(m.db, m.now, track.Filter{Pattern: m.pattern, Statuses: m.statuses, Range: m.rng})
	by := map[string]time.Duration{}
	var sum time.Duration
	for _, t := range tasks {
		d := max(0, t.Total(m.now, m.rng))
		by[t.Status()] += d
		sum += d
	}
	if sum <= 0 {
		return nil
	}
	var segs []widget.Segment
	var legend []string
	for _, s := range model.Statuses {
		if by[s] > 0 {
			c := out.StatusColor(s)
			segs = append(segs, widget.Segment{Frac: float64(by[s]) / float64(sum), Color: c})
			legend = append(legend, style.Dot(c)+" "+style.S.Muted.Render(s+" ")+style.S.Subtle.Render(when.Compact(by[s])))
		}
	}
	lines := append([]string{widget.StackedBar(segs, w), ""}, out.Flow(legend, 0, w)...)
	return lines[:min(len(lines), max(0, rows))]
}

func (m *Model) tagList() string {
	w, h := m.listSize()
	cfg := m.db.Config
	const (
		tag = iota
		tasks
		running
		duration
		share
		amount
	)
	cols := []widget.Column{
		{ID: tag, Title: "Tag", Width: 12, Flex: true},
		{ID: tasks, Title: "Tasks", Width: 5, Right: true, Prio: 3},
		{ID: running, Title: "Running", Width: 7, Right: true, Prio: 4},
		{ID: duration, Title: "Duration", Width: 13, Right: true},
		{ID: share, Title: "Share", Width: 5, Right: true, Prio: 1},
	}
	if cfg.Rate > 0 {
		cols = append(cols, widget.Column{ID: amount, Title: "Amount", Width: 12, Right: true, Prio: 2})
	}
	return widget.Table{Columns: cols, Rows: len(m.groups), Cursor: m.cur[m.tab], Empty: "No tasks here. Tag one with #.",
		Cell: func(i int, c widget.Column, selected bool) string {
			g := m.groups[i]
			s := ""
			switch c.ID {
			case tag:
				s = out.Muted("(no tag)")
				if g.Tag != "" {
					s = out.Tag("+" + g.Tag)
				}
			case tasks:
				s = fmt.Sprint(g.Tasks)
			case running:
				s = out.Dash()
				if g.Running > 0 {
					s = out.Good(fmt.Sprintf("● %d", g.Running))
				}
			case duration:
				s = when.Duration(g.D)
			case share:
				s = out.Dash()
				if m.total > 0 {
					s = fmt.Sprintf("%.0f%%", 100*float64(g.D)/float64(m.total))
				}
			case amount:
				s = track.Money(track.Amount(g.D, cfg.Rate), cfg)
			}
			if selected {
				return ansi.Strip(s)
			}
			return s
		}}.Render("Tags", info("a task counts in each of its tags"), w, h, true)
}

// ───────────────────────── Timesheet ─────────────────────────

func (m *Model) viewSheet() string {
	bw, _ := chrome.BodySize(m.w, m.h)
	s := m.sheet
	rows := m.topBody()
	inner := widget.CardInner(bw)
	if s == nil {
		return m.welcome(bw, m.h-chrome.Height)
	}
	lines := []string{style.S.Big.Render(when.HM(s.Total)) + style.S.Muted.Render("  "+s.Range.Label)}
	if rows > 1 {
		lines = append(lines, "")
		lines = append(lines, m.sheetBars(inner, rows-2)...)
	}
	per := "a column per day"
	if s.Unit == "week" {
		per = "a column per week"
	}
	top := widget.Card("Hours", info(m.filterInfo(), strings.Join(m.statuses, "/")), lines, bw, rows+widget.CardChrome, false)

	w, h := m.listSize()
	const label, total = -1, -2
	head := "Task"
	if s.ByTag {
		head = "Tag"
	}
	cols := []widget.Column{{ID: label, Title: head, Width: 14, Flex: true}}
	for i, b := range s.Buckets {
		c := widget.Column{ID: i, Title: b.Label, Width: 9, Right: true, Prio: 1 + len(s.Buckets) - i}
		if narrow := 14 + 8 + (9+widget.TableGap)*len(s.Buckets); narrow > inner {
			c.Title, c.Width = b.Short, 5
		}
		cols = append(cols, c)
	}
	cols = append(cols, widget.Column{ID: total, Title: "Total", Width: 6, Right: true})
	n := len(s.Rows)
	if n > 0 {
		n++ // the last row is the totals, which the cursor never reaches
	}
	empty := m.emptyText("tasks")
	if empty == "" {
		empty = "No time tracked " + s.Range.Label + ". [ goes back."
	}
	list := widget.Table{Columns: cols, Rows: n, Cursor: m.cur[m.tab], Empty: empty,
		Count: func(first, last int) (int, int, int) { return first + 1, min(last+1, len(s.Rows)), len(s.Rows) },
		Cell: func(i int, c widget.Column, selected bool) string {
			sums := i == len(s.Rows)
			var d time.Duration
			switch {
			case c.ID == label && sums:
				return style.S.Bold.Render("Total")
			case c.ID == label:
				r := s.Rows[i]
				if s.ByTag && r.Tag != "" && !selected {
					return out.Tag(r.Label)
				}
				return r.Label
			case c.ID == total && sums:
				d = s.Total
			case c.ID == total:
				d = s.Rows[i].Total
			case sums:
				d = s.Totals[c.ID]
			default:
				d = s.Rows[i].Cells[c.ID]
			}
			switch {
			case d == 0 && selected:
				return "·"
			case d == 0:
				return style.S.Faint.Render("·")
			case sums || c.ID == total && !selected:
				return style.S.Bold.Render(when.HM(d))
			}
			return when.HM(d)
		}}.Render("Timesheet", info(per), w, h, true)
	return m.page(top, list)
}

// sheetBars is a bar per day or week, or just their hours when short of rows.
func (m *Model) sheetBars(w, rows int) []string {
	s := m.sheet
	if rows < len(s.Buckets) { // no room for a bar each: the numbers in a line
		var parts []string
		for i, d := range s.Totals {
			if d > 0 {
				parts = append(parts, style.S.Muted.Render(s.Buckets[i].Label)+" "+style.S.Subtle.Render(when.HM(d)))
			}
		}
		lines := out.Flow(parts, 0, w)
		return lines[:min(len(lines), rows)]
	}
	var most time.Duration
	for _, d := range s.Totals {
		most = max(most, d)
	}
	var lines []string
	for i, d := range s.Totals {
		frac := 0.0
		if most > 0 {
			frac = float64(d) / float64(most)
		}
		text := style.S.Faint.Render("·")
		if d > 0 {
			text = style.S.Subtle.Render(when.HM(d))
		}
		lines = append(lines, layout.Fit(style.S.Muted.Render(s.Buckets[i].Label), 14)+"  "+widget.Bar(frac, max(4, w-25), style.C.Accent)+"  "+layout.FitLeft(text, 7))
	}
	return lines
}

// ───────────────────────── Deadlines ─────────────────────────

func (m *Model) viewDue() string {
	bw, _ := chrome.BodySize(m.w, m.h)
	rows := m.topBody()
	inner := widget.CardInner(bw)
	dated := 0
	for _, t := range track.Planned(m.db, m.plan) {
		if !t.Due.IsZero() {
			dated++
		}
	}
	risk := track.AtRisk(m.plan)
	var head string
	switch {
	case dated == 0:
		head = style.S.Muted.Render("No deadlines")
	case risk > 0:
		head = style.S.Big.Foreground(style.C.Red).Render(fmt.Sprintf("⚑ %d", risk)) + style.S.Muted.Render(fmt.Sprintf("  of %s at risk", track.Count(dated, "deadline")))
	default:
		head = style.S.Big.Render("✔ all fit") + style.S.Muted.Render("  "+track.Count(dated, "deadline"))
	}
	lines := []string{head}
	if rows > 1 {
		lines = append(lines, "")
		how := "Worked " + track.LanesText(track.Lanes(m.db)) + ", the earliest deadline first"
		if m.db.Config.Parallel == "auto" && track.Lanes(m.db) > 1 {
			how += ", as many as the timers running now"
		}
		if wh := m.db.Config.WorkHours; wh != "" {
			how += ". Left counts " + wh + " each day"
		}
		for _, l := range out.Wrap(how+".", inner) {
			lines = append(lines, style.S.Muted.Render(l))
		}
		if t := m.task(); t != nil && m.plan[t] != nil {
			lines = append(lines, "")
			lines = append(lines, out.Wrap(style.S.Bold.Render(t.Key)+"  "+track.Summary(m.plan[t]), inner)...)
		}
	}
	empty := m.emptyText("deadlines")
	if empty == "" {
		empty = "No deadlines or targets yet. In another view, d gives the selected task a deadline and t a target."
	}
	top := widget.Card("Forecast", info(m.filterInfo()), lines, bw, rows+widget.CardChrome, false)
	return m.page(top, m.taskList("Deadlines", info("earliest first"), empty, []widget.Column{
		{ID: colRef, Width: m.fitted(colRef, 2, 5), Right: true, Prio: 7},
		{ID: colIcon, Width: 1},
		{ID: colTask, Title: "Task", Width: 14, Flex: true},
		{ID: colDue, Title: "Due", Width: 11},
		{ID: colProgress, Title: "Progress", Width: 12, Prio: 6},
		{ID: colMissing, Title: "Missing", Width: m.fitted(colMissing, 8, 18), Right: true, Prio: 3},
		{ID: colLeft, Title: "Left", Width: 8, Right: true, Prio: 4},
		{ID: colForecast, Title: "Forecast", Width: m.fitted(colForecast, 8, max(16, min(60, m.w-72)))},
	}))
}

// ───────────────────────── details ─────────────────────────

// about is what there is to say about a task, in w cells and at most h lines:
// its total and progress, its description, dates and plan, then its last entries.
func (m *Model) about(t *model.Task, w, h int) []string {
	total := t.Total(m.now, nil)
	head := style.S.Big.Render(when.Compact(total))
	f := m.plan[t]
	if f != nil && f.HasTarget {
		head += style.S.Muted.Render("  of " + track.Short(f.Target))
	}
	if t.Status() == model.Running {
		head += style.S.Muted.Render("  session ") + out.Good(when.Clock(t.Open().Dur(m.now, nil)))
	}
	lines := []string{head}
	if f != nil && f.HasTarget && h > 6 {
		lines = append(lines, widget.Bar(progress(f), w, barColor(t, f)))
	}
	if h > 8 {
		lines = append(lines, "")
	}
	for _, l := range track.LogLines(m.db, t, m.now) {
		if h < 6 && strings.HasPrefix(ansi.Strip(l), "created ") {
			continue // short of rows: the sessions below have the dates
		}
		lines = append(lines, out.Wrap(l, w)...)
	}
	if m.detail != 0 || len(lines)+3 > h {
		return lines
	}
	lines = append(lines, "")
	es := track.Entries(t)
	for i := len(es) - 1; i >= 0 && len(lines) < h; i-- {
		date, what, d := m.entryText(es[i])
		lines = append(lines, layout.Spread(style.S.Muted.Render(date)+"  "+what, d, w))
	}
	return lines
}

// entryText is a session or adjustment in three parts: its date, its times or
// note, and how long it was.
func (m *Model) entryText(e track.Entry) (date, what, d string) {
	format := m.db.Config.DateFormat
	day := func(t time.Time) string { return t.Format("Mon") + " " + when.Date(t, format, false) }
	if a := e.Adjust; a != nil {
		what, d = a.Note, out.Good("+")+when.Compact(a.D)
		if a.D < 0 {
			d = out.Bad("−") + when.Compact(-a.D)
		}
		if what == "" {
			what = "by hand"
		}
		return day(a.At), style.S.Muted.Render(what), d
	}
	s := e.Session
	end := out.Good("now")
	if !s.End.IsZero() {
		end = when.Time(s.End)
		if !when.StartOfDay(s.End).Equal(when.StartOfDay(s.Start)) {
			end += " " + style.S.Muted.Render(when.Date(s.End, format, false))
		}
	}
	d = when.Compact(s.Dur(m.now, nil))
	if s.Open() {
		d = out.Good(d)
	}
	return day(s.Start), when.Time(s.Start) + style.S.Muted.Render(" to ") + end, d
}

func (m *Model) viewDetail(w, h int) string {
	t := m.db.ByID(m.detail)
	topH := m.detailTop()
	top := widget.Card(t.Key, info(t.Ref())+style.S.Muted.Render(" · ")+out.StatusBadge(t.Status()),
		m.about(t, widget.CardInner(w), widget.CardBody(topH)), w, topH, false)
	const (
		ref = iota
		date
		what
		dur
	)
	cols := []widget.Column{
		{ID: ref, Title: "#", Width: 4, Right: true},
		{ID: date, Title: "Date", Width: 14},
		{ID: what, Title: "From, to", Width: 20, Flex: true},
		{ID: dur, Title: "Duration", Width: 12, Right: true},
	}
	list := widget.Table{Columns: cols, Rows: len(m.entries), Cursor: m.dcur, Empty: "No time tracked yet: space starts it, + adds time.",
		Cell: func(i int, c widget.Column, selected bool) string {
			e := m.entries[i]
			d, wh, du := m.entryText(e)
			s := map[int]string{date: d, what: wh, dur: du}[c.ID]
			if c.ID == ref {
				s = fmt.Sprint(e.N)
				if e.Adjust != nil {
					s = "a" + s
				}
				s = out.Muted(s)
			}
			if selected {
				return ansi.Strip(s)
			}
			return s
		}}.Render("Sessions", info("latest first"), w, h-topH-layout.GapY, true)
	return layout.Stack(top, list)
}
