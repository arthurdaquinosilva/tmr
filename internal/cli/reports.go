package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

func cmdReport(c *Ctx) error {
	by := c.S("by")
	if by == "" {
		by = "task"
	}
	if by != "task" && by != "tag" {
		return fail.New("Unknown --by %q. Use: task, tag", by)
	}
	if c.B("json") {
		if c.B("watch") {
			return fail.New("Use --watch or --json, not both")
		}
		if by == "tag" {
			return fail.New("--json lists tasks, each with its tags; use it without --by tag")
		}
		c.str["format"] = "json"
		return cmdExport(c)
	}
	if c.B("watch") {
		f, err := c.Filter(firstArg(c))
		if err != nil {
			return err
		}
		return openUI(c, uiTarget{tab: "report", filter: f, byTag: by == "tag"})
	}
	var text string
	var err error
	if by == "tag" {
		text, err = renderByTag(c)
	} else {
		text, err = renderReport(c)
	}
	if err == nil {
		c.Print(text)
	}
	return err
}

// filterLabels name the filters in effect, for footers: +clientA · running/paused · today.
func filterLabels(f track.Filter) []string {
	var labels []string
	switch p := f.Pattern; {
	case p == "" || p == "all":
	case strings.HasPrefix(p, "+"):
		labels = append(labels, p)
	default:
		labels = append(labels, `"`+p+`"`)
	}
	if f.Statuses != nil {
		labels = append(labels, strings.Join(f.Statuses, "/"))
	}
	if f.Range != nil {
		labels = append(labels, f.Range.Label)
	}
	return labels
}

func noTasks(labels []string, hint string) string {
	if len(labels) > 0 {
		return out.Muted("No tasks matching " + strings.Join(labels, " · "))
	}
	return out.Muted("No tasks yet. Start one with: " + hint)
}

func notesLine(notes []string) [2]string {
	return [2]string{strings.Join(notes, out.Muted(" · ")), ""}
}

func renderByTag(c *Ctx) (string, error) {
	cfg := c.Cfg()
	f, err := c.Filter(firstArg(c))
	if err != nil {
		return "", err
	}
	tasks, err := track.Select(c.DB, c.Now, f)
	if err != nil {
		return "", err
	}
	rate, round, err := track.Billing(c.S("rate"), c.S("round"), cfg)
	if err != nil {
		return "", err
	}
	labels := filterLabels(f)
	if len(tasks) == 0 {
		return noTasks(labels, "tmr start <task> +tag"), nil
	}
	groups, total := track.ByTag(tasks, c.Now, f.Range, round)
	t := out.Table{Title: "Tags", Info: out.Muted(strings.Join(labels, " · ")), Columns: []out.Column{
		{Header: "Tag", Max: 40, Flex: true},
		{Header: "Tasks", Align: out.Right},
		{Header: "Running", Align: out.Right, Drop: 3},
		{Header: "Duration", Align: out.Right},
		{Header: "Share", Align: out.Right, Drop: 2},
	}}
	if rate > 0 {
		t.Columns = append(t.Columns, out.Column{Header: "Amount", Align: out.Right, Drop: 1})
	}
	tagged := 0
	for _, g := range groups {
		name := out.Muted("(no tag)")
		if g.Tag != "" {
			name = out.Tag("+" + g.Tag)
			tagged++
		}
		running, d := out.Dash(), when.Duration(g.D)
		if g.Running > 0 {
			running, d = out.Good(fmt.Sprintf("● %d", g.Running)), out.Good(d)
		}
		share := out.Dash()
		if total > 0 {
			share = fmt.Sprintf("%d%%", int(float64(g.D)/float64(total)*100+0.5))
		}
		row := []string{name, itoa(g.Tasks), running, d, share}
		if rate > 0 {
			row = append(row, track.Money(track.Amount(g.D, rate), cfg))
		}
		t.Rows = append(t.Rows, row)
	}
	right := out.Muted("Total ") + out.Bold(when.Duration(total))
	if rate > 0 {
		right += "  " + out.Muted("·") + "  " + out.Bold(track.Money(track.Amount(total, rate), cfg))
	}
	t.Footer = [][2]string{{pluralize(len(tasks), "task") + " · " + pluralize(tagged, "tag"), right}}
	var notes []string
	if slices.ContainsFunc(tasks, func(t *model.Task) bool { return len(t.Tags) > 1 }) {
		notes = append(notes, out.Muted("a task with several tags counts in each, the total counts it once"))
	}
	if round > 0 {
		notes = append(notes, out.Muted("each task rounded up to "+short(round)))
	}
	if len(notes) > 0 {
		t.Footer = append(t.Footer, notesLine(notes))
	}
	return t.Render(c.Term()), nil
}

func renderReport(c *Ctx) (string, error) {
	cfg := c.Cfg()
	f, err := c.Filter(firstArg(c))
	if err != nil {
		return "", err
	}
	tasks, err := track.Select(c.DB, c.Now, f)
	if err != nil {
		return "", err
	}
	rate, round, err := track.Billing(c.S("rate"), c.S("round"), cfg)
	if err != nil {
		return "", err
	}
	labels := filterLabels(f)
	if len(tasks) == 0 {
		return noTasks(labels, "tmr start <task>"), nil
	}
	tagged := slices.ContainsFunc(tasks, func(t *model.Task) bool { return len(t.Tags) > 0 })
	targeted := slices.ContainsFunc(tasks, func(t *model.Task) bool { _, ok := track.Target(t, cfg); return ok })
	dated := slices.ContainsFunc(tasks, func(t *model.Task) bool { return !t.Due.IsZero() })
	plan := track.Plan(c.DB, c.Now)

	tbl := out.Table{Title: "Report", Info: out.Muted(strings.Join(labels, " · ")), Columns: []out.Column{
		{Header: "ID", Align: out.Right},
		{Header: "Status", Compact: iconOnly},
		{Header: "Task", Max: 32, Flex: true},
		{Header: "Description", Max: 40, Drop: 7},
	}}
	if tagged {
		tbl.Columns = append(tbl.Columns, out.Column{Header: "Tags", Max: 30, Drop: 7.5})
	}
	tbl.Columns = append(tbl.Columns,
		out.Column{Header: "First start", Align: out.Center, Drop: 9},
		out.Column{Header: "Last pause", Align: out.Center, Drop: 10},
		out.Column{Header: "Duration", Align: out.Right})
	if rate > 0 {
		tbl.Columns = append(tbl.Columns, out.Column{Header: "Amount", Align: out.Right, Drop: 5})
	}
	if targeted {
		tbl.Columns = append(tbl.Columns, out.Column{Header: "Missing", Align: out.Right, Drop: 3})
	}
	if dated {
		tbl.Columns = append(tbl.Columns, out.Column{Header: "Due", Align: out.Center, Drop: 6},
			out.Column{Header: "Left", Align: out.Right, Drop: 4}, out.Column{Header: "Forecast", Drop: 2})
	}
	var total time.Duration
	sorted := f.Sort == "" || f.Sort == "status"
	for i, t := range tasks {
		if sorted && i > 0 && t.Status() == model.Finished && tasks[i-1].Status() != model.Finished {
			tbl.Rows = append(tbl.Rows, nil) // a blank line before the finished tasks
		}
		d := when.RoundUp(t.Total(c.Now, f.Range), round)
		total += d
		desc := out.Dash()
		if t.Description != "" {
			desc = t.Description
		}
		row := []string{out.Muted(t.Ref()), out.StatusBadge(t.Status()), t.Key, desc}
		if tagged {
			tg := track.Tags(t, false)
			if tg == "" {
				tg = out.Dash()
			}
			row = append(row, tg)
		}
		row = append(row, c.stamp(t.FirstStart()), c.stamp(t.LastPause()), track.Dur(d, cfg, t, t.Status() == model.Running))
		if rate > 0 {
			row = append(row, track.Money(track.Amount(d, rate), cfg))
		}
		if targeted {
			row = append(row, track.Missing(t, cfg, c.Now, false))
		}
		if dated {
			fc := plan[t]
			if t.Due.IsZero() || fc == nil {
				row = append(row, out.Dash(), out.Dash(), out.Dash())
			} else {
				row = append(row, c.stamp(t.Due), track.Left(fc, false), track.Verdict(fc, false))
			}
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	left := strings.Join(append([]string{pluralize(len(tasks), "task")}, track.StatusCounts(tasks)...), out.Muted(" · "))
	right := out.Muted("Total ") + out.Bold(when.Duration(total))
	if rate > 0 {
		right += "  " + out.Muted("·") + "  " + out.Bold(track.Money(track.Amount(total, rate), cfg))
	}
	tbl.Footer = [][2]string{{left, right}}
	var notes []string
	if round > 0 {
		notes = append(notes, out.Muted("each task rounded up to "+short(round)))
	}
	if rate > 0 {
		notes = append(notes, out.Muted(track.Money(rate, cfg)+"/h"))
	}
	if targeted && cfg.Threshold != "" {
		notes = append(notes, out.Muted("target "+cfg.Threshold+" per task"))
	}
	if dated {
		notes = append(notes, track.PlanNotes(plan, cfg)...)
	}
	n := 0
	for _, t := range track.Forgotten(c.DB, c.Now) {
		if slices.Contains(tasks, t) {
			n++
		}
	}
	if n > 0 {
		notes = append(notes, out.Warn(fmt.Sprintf("⚠ %s running over %s without a pause (tmr st)", pluralize(n, "timer"), cfg.WarnAfter)))
	}
	if len(notes) > 0 {
		tbl.Footer = append(tbl.Footer, notesLine(notes))
	}
	return tbl.Render(c.Term()), nil
}

// ───────────────────────── log ─────────────────────────

func cmdLog(c *Ctx) error {
	task, err := track.Require(c.DB, c.Args[0])
	if err != nil {
		return err
	}
	if c.B("json") {
		if c.B("watch") {
			return fail.New("Use --watch or --json, not both")
		}
		_, err := c.Stdout.Write(store.Indent(logJSON(c, task)))
		return err
	}
	if c.B("watch") {
		return openUI(c, uiTarget{tab: "now", task: task.ID})
	}
	c.Print(renderLog(c, task))
	return nil
}

type logSession struct {
	Ref     string  `json:"ref"`
	Start   string  `json:"start"`
	End     *string `json:"end"`
	Seconds int64   `json:"seconds"`
}

type logAdjustment struct {
	Ref     string `json:"ref"`
	At      string `json:"at"`
	Seconds int64  `json:"seconds"`
	Note    string `json:"note"`
}

type logOut struct {
	ID           string          `json:"id"`
	Key          string          `json:"key"`
	Status       string          `json:"status"`
	Description  string          `json:"description"`
	Tags         []string        `json:"tags"`
	CreatedAt    string          `json:"createdAt"`
	FinishedAt   *string         `json:"finishedAt"`
	Due          *string         `json:"due"`
	Sessions     []logSession    `json:"sessions"`
	Adjustments  []logAdjustment `json:"adjustments"`
	TotalSeconds int64           `json:"totalSeconds"`
}

func logJSON(c *Ctx, t *model.Task) logOut {
	o := logOut{ID: t.Ref(), Key: t.Key, Status: t.Status(), Description: t.Description, Tags: tags(t), CreatedAt: store.FormatTime(t.CreatedAt),
		FinishedAt: optISO(t.FinishedAt), Due: optISO(t.Due), Sessions: []logSession{}, Adjustments: []logAdjustment{}, TotalSeconds: secs(t.Total(c.Now, nil))}
	for i, s := range t.Sessions {
		o.Sessions = append(o.Sessions, logSession{Ref: itoa(i + 1), Start: store.FormatTime(s.Start), End: optISO(s.End), Seconds: secs(s.Dur(c.Now, nil))})
	}
	for i, a := range t.Adjustments {
		o.Adjustments = append(o.Adjustments, logAdjustment{Ref: "a" + itoa(i+1), At: store.FormatTime(a.At), Seconds: secs(a.D), Note: a.Note})
	}
	return o
}

func renderLog(c *Ctx, t *model.Task) string {
	cfg := c.Cfg()
	title := t.Key
	info := out.Muted(t.Ref()+" · ") + out.StatusBadge(t.Status())
	above := track.LogLines(c.DB, t, c.Now)
	entries := track.Entries(t)
	if len(entries) == 0 {
		return out.Card(title, info, append(above, "", out.Muted("No time tracked yet.")), c.Term())
	}
	tbl := out.Table{Title: title, Info: info, Above: above, Columns: []out.Column{
		{Header: "#", Align: out.Right},
		{Header: "Date", Align: out.Center},
		{Header: "Start", Align: out.Center},
		{Header: "End", Align: out.Center, Drop: 2},
		{Header: "Duration", Align: out.Right},
		{Header: "Note", Max: 40, Flex: true, Drop: 3},
	}}
	hasNotes := false
	for _, e := range entries {
		if s := e.Session; s != nil {
			end := out.Good("now")
			if !s.End.IsZero() {
				end = when.Time(s.End)
				if !when.StartOfDay(s.End).Equal(when.StartOfDay(s.Start)) {
					end += " " + out.Muted("("+when.Date(s.End, cfg.DateFormat, false)+")")
				}
			}
			d := when.Duration(s.Dur(c.Now, nil))
			if s.Open() {
				d = out.Good(d)
			}
			tbl.Rows = append(tbl.Rows, []string{itoa(e.N), when.Date(s.Start, cfg.DateFormat, false), when.Time(s.Start), end, d, ""})
			continue
		}
		a := e.Adjust
		sign := out.Good("+")
		if a.D < 0 {
			sign = out.Bad("−")
		}
		note := a.Note
		if note == "" {
			note = out.Muted(map[bool]string{true: "added", false: "subtracted"}[a.D >= 0])
		}
		hasNotes = true
		tbl.Rows = append(tbl.Rows, []string{out.Muted("a" + itoa(e.N)), when.Date(a.At, cfg.DateFormat, false), out.Dash(), out.Dash(), sign + when.Duration(abs(a.D)), note})
	}
	if !hasNotes {
		tbl = dropEmpty(tbl, map[string]bool{"Note": true})
	}
	total := t.Total(c.Now, nil)
	totalText := out.Bold(when.Duration(total))
	if track.Reached(total, cfg, t) {
		totalText = track.Dur(total, cfg, t, false)
	}
	tbl.Footer = [][2]string{{"", out.Muted("Total ") + totalText}}
	return tbl.Render(c.Term())
}

func abs(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// ───────────────────────── export ─────────────────────────

type exportRow struct {
	ID               string          `json:"id"`
	Key              string          `json:"key"`
	Status           string          `json:"status"`
	Description      string          `json:"description"`
	Tags             []string        `json:"tags"`
	FirstActivity    string          `json:"firstActivity"`
	LastActivity     string          `json:"lastActivity"`
	FirstStart       *string         `json:"firstStart"`
	LastPause        *string         `json:"lastPause"`
	Seconds          int64           `json:"seconds"`
	Duration         string          `json:"duration"`
	OverThreshold    bool            `json:"overThreshold"`
	Due              *string         `json:"due"`
	EstimateSeconds  *int64          `json:"estimateSeconds"`
	TargetSeconds    *int64          `json:"targetSeconds"`
	RemainingSeconds *int64          `json:"remainingSeconds"`
	Forecast         *string         `json:"forecast"`
	LeftSeconds      *int64          `json:"leftSeconds"`
	SlackSeconds     *int64          `json:"slackSeconds"`
	Amount           *float64        `json:"amount,omitempty"`
	Sessions         any             `json:"sessions,omitempty"`
	Adjustments      any             `json:"adjustments,omitempty"`
	task             *model.Task     `json:"-"`
	fc               *model.Forecast `json:"-"`
	d                time.Duration   `json:"-"`
}

func exportRows(c *Ctx, tasks []*model.Task, r *model.Range, rate float64, round time.Duration) []exportRow {
	plan := track.Plan(c.DB, c.Now)
	var rows []exportRow
	for _, t := range tasks {
		d := when.RoundUp(t.Total(c.Now, r), round)
		row := exportRow{ID: t.Ref(), Key: t.Key, Status: t.Status(), Description: t.Description, Tags: tags(t),
			FirstActivity: store.FormatTime(t.FirstActivity()), LastActivity: store.FormatTime(t.LastActivity(c.Now)),
			FirstStart: optISO(t.FirstStart()), LastPause: optISO(t.LastPause()), Seconds: secs(d), Duration: when.Duration(d),
			OverThreshold: track.Reached(d, c.Cfg(), t), Due: optISO(t.Due), EstimateSeconds: optSecs(t.Estimate, t.Estimate > 0),
			task: t, fc: plan[t], d: d}
		row.TargetSeconds, row.RemainingSeconds, row.LeftSeconds, row.SlackSeconds, row.Forecast = forecastFields(plan[t])
		if rate > 0 {
			amount := float64(int64(track.Amount(d, rate)*100+0.5)) / 100
			row.Amount = &amount
		}
		rows = append(rows, row)
	}
	return rows
}

func csvField(v string) string {
	if strings.ContainsAny(v, "\",\n\r") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}

func orEmpty[T any](p *T) string {
	if p == nil {
		return ""
	}
	return fmt.Sprint(*p)
}

func cmdExport(c *Ctx) error {
	cfg := c.Cfg()
	format := strings.ToLower(c.S("format"))
	if format == "" {
		format = "json"
	}
	f, err := c.Filter(firstArg(c))
	if err != nil {
		return err
	}
	tasks, err := track.Select(c.DB, c.Now, f)
	if err != nil {
		return err
	}
	rate, round, err := track.Billing(c.S("rate"), c.S("round"), cfg)
	if err != nil {
		return err
	}
	rows := exportRows(c, tasks, f.Range, rate, round)
	var text string
	switch format {
	case "json":
		for i := range rows {
			rows[i].Sessions = store.SessionsJSON(rows[i].task)
			rows[i].Adjustments = store.AdjustmentsJSON(rows[i].task)
		}
		if rows == nil {
			rows = []exportRow{}
		}
		text = strings.TrimRight(string(store.Indent(rows)), "\n")
	case "csv":
		// New columns go at the end, so scripts reading the old ones by position keep working.
		head := []string{"task", "status", "description", "first_activity", "last_activity", "seconds", "duration", "id", "first_start",
			"last_pause", "due", "estimate_seconds", "forecast", "target_seconds", "missing_seconds", "tags"}
		if rate > 0 {
			head = append(head, "amount")
		}
		lines := []string{strings.Join(head, ",")}
		for _, r := range rows {
			cells := []string{r.Key, r.Status, r.Description, r.FirstActivity, r.LastActivity, fmt.Sprint(r.Seconds), r.Duration, r.ID,
				orEmpty(r.FirstStart), orEmpty(r.LastPause), orEmpty(r.Due), orEmpty(r.EstimateSeconds), orEmpty(r.Forecast),
				orEmpty(r.TargetSeconds), orEmpty(r.RemainingSeconds), track.Tags(r.task, true)}
			if rate > 0 {
				cells = append(cells, fmt.Sprintf("%.2f", *r.Amount))
			}
			for i := range cells {
				cells[i] = csvField(cells[i])
			}
			lines = append(lines, strings.Join(cells, ","))
		}
		text = strings.Join(lines, "\n")
	case "md", "markdown":
		text = exportMarkdown(c, tasks, rows, rate, round)
	default:
		return fail.New("Unknown format %q. Use: json, csv, md", format)
	}
	if file := c.S("output"); file != "" {
		if err := os.WriteFile(file, []byte(text+"\n"), 0o644); err != nil {
			return fail.New("Could not write %s: %v", file, err)
		}
		c.Print(out.Good("✔") + " Exported " + pluralize(len(rows), "task") + " to " + file)
		return nil
	}
	_, err = fmt.Fprintln(c.Stdout, text)
	return err
}

func exportMarkdown(c *Ctx, tasks []*model.Task, rows []exportRow, rate float64, round time.Duration) string {
	cfg := c.Cfg()
	esc := func(s string) string { return strings.ReplaceAll(s, "|", `\|`) }
	line := func(cells []string) string { return "| " + strings.Join(cells, " | ") + " |" }
	tagged := slices.ContainsFunc(tasks, func(t *model.Task) bool { return len(t.Tags) > 0 })
	targeted := slices.ContainsFunc(tasks, func(t *model.Task) bool { _, ok := track.Target(t, cfg); return ok })
	dated := slices.ContainsFunc(tasks, func(t *model.Task) bool { return !t.Due.IsZero() })
	head := []string{"ID", "Status", "Task", "Description"}
	align := []string{"---:", "---", "---", "---"}
	if tagged {
		head, align = append(head, "Tags"), append(align, "---")
	}
	head, align = append(head, "First start", "Last pause", "Duration"), append(align, ":---:", ":---:", "---:")
	if rate > 0 {
		head, align = append(head, "Amount"), append(align, "---:")
	}
	if targeted {
		head, align = append(head, "Missing"), append(align, "---:")
	}
	if dated {
		head, align = append(head, "Due", "Left", "Forecast"), append(align, ":---:", "---:", "---")
	}
	var total time.Duration
	lines := []string{line(head), line(align)}
	for _, r := range rows {
		total += r.d
		desc := r.Description
		if desc == "" {
			desc = "—"
		}
		dur := r.Duration
		if r.OverThreshold {
			dur += " ⚑"
		}
		cells := []string{r.ID, r.Status, esc(r.Key), esc(desc)}
		if tagged {
			tg := track.Tags(r.task, true)
			if tg == "" {
				tg = "—"
			}
			cells = append(cells, esc(tg))
		}
		cells = append(cells, track.Stamp(r.task.FirstStart(), cfg, true), track.Stamp(r.task.LastPause(), cfg, true), dur)
		if rate > 0 {
			cells = append(cells, track.Money(*r.Amount, cfg))
		}
		if targeted {
			cells = append(cells, track.Missing(r.task, cfg, c.Now, true))
		}
		if dated {
			if r.task.Due.IsZero() || r.fc == nil {
				cells = append(cells, "—", "—", "—")
			} else {
				cells = append(cells, track.Stamp(r.task.Due, cfg, true), track.Left(r.fc, true), track.Verdict(r.fc, true))
			}
		}
		lines = append(lines, line(cells))
	}
	totalRow := []string{"", "", "", ""}
	if tagged {
		totalRow = append(totalRow, "")
	}
	totalRow = append(totalRow, "", "**Total**", "**"+when.Duration(total)+"**")
	if rate > 0 {
		totalRow = append(totalRow, "**"+track.Money(track.Amount(total, rate), cfg)+"**")
	}
	if targeted {
		totalRow = append(totalRow, "")
	}
	if dated {
		totalRow = append(totalRow, "", "", "")
	}
	lines = append(lines, line(totalRow))
	var notes []string
	if round > 0 {
		notes = append(notes, "each task rounded up to "+short(round))
	}
	if rate > 0 {
		notes = append(notes, track.Money(rate, cfg)+"/h")
	}
	if cfg.Threshold != "" {
		notes = append(notes, "target "+cfg.Threshold+" per task, ⚑ = reached")
	}
	if dated {
		if b := track.BehindNote(track.Plan(c.DB, c.Now)); b != "" {
			notes = append(notes, b)
		}
		if cfg.WorkHours != "" {
			notes = append(notes, "Left counts "+cfg.WorkHours+" each day")
		}
	}
	if len(notes) > 0 {
		lines = append(lines, "", "_"+strings.Join(notes, " · ")+"_")
	}
	return strings.Join(lines, "\n")
}
