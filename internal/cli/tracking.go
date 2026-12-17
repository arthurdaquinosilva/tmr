package cli

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

func (c *Ctx) targetFlag() string {
	if t := c.S("target"); t != "" {
		return t
	}
	return c.S("estimate")
}

func cmdStart(c *Ctx) error {
	if c.B("all") {
		switch {
		case len(c.Args) > 0:
			return fail.New("Give a task or --all, not both")
		case c.S("due") != "" || c.targetFlag() != "":
			return fail.New("--due and --target set one task: tmr start <task> --due <when>")
		case c.B("exclusive"):
			return fail.New("--all and --exclusive conflict: only one task can run with --exclusive")
		}
		return c.Apply(track.StartAll(c.DB, c.Now, c.S("at")))
	}
	return c.Apply(track.Start(c.DB, c.Now, c.Args, track.StartOpts{At: c.S("at"), Exclusive: c.B("exclusive"), Due: c.S("due"), Target: c.targetFlag()}))
}

func cmdNew(c *Ctx) error {
	return c.Apply(track.Create(c.DB, c.Now, c.Args, c.S("due"), c.targetFlag()))
}

func cmdSwitch(c *Ctx) error {
	return c.Apply(track.Start(c.DB, c.Now, c.Args, track.StartOpts{At: c.S("at"), Exclusive: true}))
}

func firstArg(c *Ctx) string {
	if len(c.Args) > 0 {
		return c.Args[0]
	}
	return ""
}

func cmdPause(c *Ctx) error { return c.Apply(track.Pause(c.DB, c.Now, firstArg(c), c.S("at"))) }

func cmdResume(c *Ctx) error {
	if c.B("all") {
		if len(c.Args) > 0 {
			return fail.New("Give a task or --all, not both")
		}
		return c.Apply(track.ResumeAll(c.DB, c.Now, c.S("at")))
	}
	return c.Apply(track.Resume(c.DB, c.Now, firstArg(c), c.S("at")))
}

func cmdFinish(c *Ctx) error { return c.Apply(track.Finish(c.DB, c.Now, c.Args, c.S("at"))) }

func cmdCancel(c *Ctx) error { return c.Apply(track.Cancel(c.DB, c.Now, firstArg(c))) }

// ───────────────────────── status ─────────────────────────

func statusTasks(c *Ctx) []*model.Task {
	statuses := []string{model.Running, model.Paused}
	if c.B("all") {
		statuses = model.Statuses
	}
	tasks := c.DB.ByStatus(statuses...)
	model.SortStatus(tasks, c.Now)
	return tasks
}

func cmdStatus(c *Ctx) error {
	n := 0
	for _, f := range []string{"json", "short", "watch"} {
		if c.B(f) {
			n++
		}
	}
	if n > 1 {
		return fail.New("Use only one of --json, --short, --watch")
	}
	switch {
	case c.B("json"):
		_, err := c.Stdout.Write(store.Indent(statusJSON(c)))
		return err
	case c.B("short"):
		if line := shortStatus(c); line != "" {
			c.Print(line)
		}
		return nil
	case c.B("watch"):
		return openUI(c, uiTarget{tab: "now", all: c.B("all")})
	}
	c.Print(renderStatus(c))
	return nil
}

// shortStatus is one line for prompts and tmux: "● api 00:12:03 +1".
func shortStatus(c *Ctx) string {
	running := c.DB.ByStatus(model.Running)
	if len(running) == 0 {
		return ""
	}
	model.SortStatus(running, c.Now)
	more := ""
	if len(running) > 1 {
		more = " +" + itoa(len(running)-1)
	}
	t := running[0]
	return out.StatusIcon(model.Running) + " " + t.Key + " " + when.Clock(t.Open().Dur(c.Now, nil)) + more
}

func welcome(c *Ctx) string {
	cmd := func(s string, w int) string { return out.Pad(out.Key(s), w, out.Left) }
	return out.Card("Welcome to tmr", "", []string{
		"Nothing tracked yet. To begin:",
		"",
		cmd(`tmr start "Write report"`, 26) + out.Muted("start a timer (a new task, or resume one)"),
		out.Key("tmr pause") + " / " + cmd("tmr up", 14) + out.Muted("pause, then resume where you were"),
		cmd("tmr ui", 26) + out.Muted("watch the clocks tick, start and pause"),
		cmd("tmr r", 26) + out.Muted("report of every task"),
		cmd("tmr help", 26) + out.Muted("every command"),
	}, c.Term())
}

func renderStatus(c *Ctx) string {
	tasks := statusTasks(c)
	cfg := c.Cfg()
	if len(tasks) == 0 && len(c.DB.Tasks) == 0 {
		return welcome(c)
	}
	plan := track.Plan(c.DB, c.Now)
	todayD, todayN := track.Today(c.DB, c.Now)
	footer := [][2]string{{out.Muted("Today ") + out.Bold(when.Duration(todayD)) + out.Muted(" across "+pluralize(todayN, "task")), out.Bad(track.BehindNote(plan))}}
	for _, t := range track.Forgotten(c.DB, c.Now) {
		footer = append(footer, [2]string{track.ForgottenLine(t, c.Now, cfg), ""})
	}
	info := out.Muted(c.Now.Format("Mon") + " " + when.Stamp(c.Now, cfg.DateFormat))
	if len(tasks) == 0 {
		lines := []string{out.Muted("Nothing running or paused. Start something: ") + out.Key("tmr start <task>"), ""}
		for _, f := range footer {
			lines = append(lines, strings.TrimSpace(f[0]+"  "+f[1]))
		}
		return out.Card("Now", info, lines, c.Term())
	}
	type line struct {
		row     []string
		session string
		details []string
	}
	var lines []line
	for _, t := range tasks {
		session := out.Muted("last active " + when.Ago(c.Now.Sub(t.LastActivity(c.Now))))
		if s := t.Open(); s != nil {
			session = out.Good("▶ "+when.Clock(s.Dur(c.Now, nil))) + out.Muted(" since "+track.ClockOrDate(s.Start, c.Now, cfg))
		}
		forecast := ""
		if f := plan[t]; f != nil {
			forecast = track.Summary(f)
			if f.HasDue() {
				forecast = out.Muted("due "+c.stamp(f.Due)+" · ") + forecast
			}
		}
		lines = append(lines, line{session: session, details: []string{forecast, track.Tags(t, false), out.Muted(t.Description)},
			row: []string{out.Muted(t.Ref()), out.StatusBadge(t.Status()), t.Key, track.Dur(t.Total(c.Now, nil), cfg, t, false)}})
	}
	// The session has a column of its own when there is room, else it leads
	// the details below the task.
	tbl := out.Table{Title: "Now", Info: info, Footer: footer, UnderAt: 2, Columns: []out.Column{
		{Header: "ID", Align: out.Right},
		{Header: "Status", Compact: iconOnly},
		{Header: "Task", Max: 32, Flex: true},
		{Header: "Session"},
		{Header: "Total", Align: out.Right},
	}}
	for _, l := range lines {
		tbl.Rows = append(tbl.Rows, slices.Insert(slices.Clone(l.row), 3, l.session))
		tbl.Under = append(tbl.Under, filled(l.details))
	}
	if !tbl.Fits(c.Term()) {
		tbl.Columns = slices.Delete(tbl.Columns, 3, 4)
		for i, l := range lines {
			tbl.Rows[i] = l.row
			tbl.Under[i] = filled(append([]string{l.session}, l.details...))
		}
	}
	return tbl.Render(c.Term())
}

// filled is pieces without the empty ones.
func filled(pieces []string) []string {
	return slices.DeleteFunc(slices.Clone(pieces), func(p string) bool { return p == "" })
}

// iconOnly is a Status column's compact form: just its icon.
var iconOnly = &out.Compact{Cell: out.BadgeIcon}

// dropEmpty removes the named columns from a table.
func dropEmpty(t out.Table, drop map[string]bool) out.Table {
	var keep []int
	var cols []out.Column
	for i, col := range t.Columns {
		if !drop[col.Header] {
			keep = append(keep, i)
			cols = append(cols, col)
		}
	}
	rows := make([][]string, len(t.Rows))
	for r, row := range t.Rows {
		if row == nil {
			continue
		}
		for _, i := range keep {
			if i < len(row) {
				rows[r] = append(rows[r], row[i])
			}
		}
	}
	t.Columns, t.Rows = cols, rows
	return t
}

func secs(d time.Duration) int64 { return int64(d / time.Second) }

func optSecs(d time.Duration, ok bool) *int64 {
	if !ok {
		return nil
	}
	s := secs(d)
	return &s
}

func optISO(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := store.FormatTime(t)
	return &s
}

type statusRow struct {
	ID              string   `json:"id"`
	Key             string   `json:"key"`
	Status          string   `json:"status"`
	Description     string   `json:"description"`
	Tags            []string `json:"tags"`
	Since           *string  `json:"since"`
	SessionSeconds  *int64   `json:"sessionSeconds"`
	TotalSeconds    int64    `json:"totalSeconds"`
	OverThreshold   bool     `json:"overThreshold"`
	LastActivity    string   `json:"lastActivity"`
	Due             *string  `json:"due"`
	EstimateSeconds *int64   `json:"estimateSeconds"`
	TargetSeconds   *int64   `json:"targetSeconds"`
	MissingSeconds  *int64   `json:"missingSeconds"`
	Forecast        *string  `json:"forecast"`
	LeftSeconds     *int64   `json:"leftSeconds"`
	SlackSeconds    *int64   `json:"slackSeconds"`
}

func forecastFields(f *model.Forecast) (target, missing, left, slack *int64, state *string) {
	if f == nil {
		return
	}
	s := f.State
	return optSecs(f.Target, f.HasTarget), optSecs(f.Remaining, f.HasTarget), optSecs(f.Available, f.HasAvailable),
		optSecs(f.Slack, f.HasAvailable), &s
}

func tags(t *model.Task) []string {
	if t.Tags == nil {
		return []string{}
	}
	return append([]string{}, t.Tags...)
}

func statusJSON(c *Ctx) any {
	plan := track.Plan(c.DB, c.Now)
	rows := []statusRow{}
	for _, t := range statusTasks(c) {
		total := t.Total(c.Now, nil)
		row := statusRow{ID: t.Ref(), Key: t.Key, Status: t.Status(), Description: t.Description, Tags: tags(t),
			TotalSeconds: secs(total), OverThreshold: track.Reached(total, c.Cfg(), t), LastActivity: store.FormatTime(t.LastActivity(c.Now)),
			Due: optISO(t.Due), EstimateSeconds: optSecs(t.Estimate, t.Estimate > 0)}
		if s := t.Open(); s != nil {
			row.Since = optISO(s.Start)
			row.SessionSeconds = optSecs(s.Dur(c.Now, nil), true)
		}
		row.TargetSeconds, row.MissingSeconds, row.LeftSeconds, row.SlackSeconds, row.Forecast = forecastFields(plan[t])
		rows = append(rows, row)
	}
	d, n := track.Today(c.DB, c.Now)
	return map[string]any{"tasks": rows, "today": map[string]any{"seconds": secs(d), "tasks": n}}
}

func itoa(n int) string { return strconv.Itoa(n) }
