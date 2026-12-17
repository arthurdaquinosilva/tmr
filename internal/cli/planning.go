package cli

import (
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// setAll sets (or clears) the same deadline or target on many tasks, then
// shows each one's forecast.
func setAll(c *Ctx, due bool) error {
	what, field := "a target", "own target"
	if due {
		what, field = "a deadline", "deadline"
	}
	text := strings.TrimSpace(strings.Join(c.Args, " "))
	if c.B("clear") && text != "" {
		return fail.New("Give %s or --clear, not both", what)
	}
	if !c.B("clear") && text == "" {
		if due {
			return fail.New("Missing %s. Use: tmr due --all <when>", what)
		}
		return fail.New("Missing %s. Use: tmr target --all <time>", what)
	}
	// Parse first: bad input changes nothing.
	var at time.Time
	var goal time.Duration
	var err error
	if !c.B("clear") {
		if due {
			at, err = when.ParseDue(text, c.Now, c.Cfg().DateFormat)
		} else {
			goal, err = track.ParseTarget(text)
		}
		if err != nil {
			return err
		}
	}
	statuses, err := track.ParseStatuses(c.S("status"))
	if err != nil {
		return err
	}
	targets, err := track.Unfinished(c.DB, statuses)
	if err != nil {
		if statuses == nil {
			return fail.New("No unfinished tasks to give %s. To include finished ones: -s finished", what)
		}
		return err
	}
	for _, t := range targets {
		if due {
			t.Due = at
		} else {
			t.Estimate = goal
		}
	}
	c.Dirty = true
	n := pluralize(len(targets), "task")
	if c.B("clear") {
		c.Print(out.Good("✔") + " Cleared the " + field + " of " + n)
	} else {
		shown := "now target " + out.Bold(short(goal)) + " each"
		if due {
			shown = "due " + out.Bold(c.stamp(at))
		}
		c.Print(out.Good("✔") + " " + n + " " + shown)
		plan := track.Plan(c.DB, c.Now)
		w := nameWidth(targets)
		for _, t := range targets {
			detail := track.Missing(t, c.Cfg(), c.Now, false)
			if f := plan[t]; f != nil {
				detail = track.Summary(f)
			}
			c.Print(out.Flow([]string{"  " + out.Pad(out.Muted(t.Ref()), 4, out.Right) + "  " + out.Pad(out.Bold(t.Key), w, out.Left), detail}, 8, c.Term())...)
		}
		if b := track.BehindNote(plan); b != "" {
			c.Print("  " + out.Bad(b))
		}
	}
	c.Print(out.Muted(n + " changed · tmr undo reverts all of them"))
	return nil
}

func nameWidth(tasks []*model.Task) int {
	w := 0
	for _, t := range tasks {
		w = max(w, out.Width(t.Key))
	}
	return min(32, w)
}

// listPlan shows every unfinished task with a deadline or a target, in the
// order the forecast works them.
func listPlan(c *Ctx) error {
	cfg := c.Cfg()
	plan := track.Plan(c.DB, c.Now)
	open := track.Planned(c.DB, plan)
	if c.B("json") {
		type row struct {
			ID             string  `json:"id"`
			Key            string  `json:"key"`
			Due            *string `json:"due"`
			TargetSeconds  *int64  `json:"targetSeconds"`
			MissingSeconds *int64  `json:"missingSeconds"`
			LeftSeconds    *int64  `json:"leftSeconds"`
			SlackSeconds   *int64  `json:"slackSeconds"`
			Forecast       string  `json:"forecast"`
		}
		rows := []row{}
		for _, t := range open {
			f := plan[t]
			r := row{ID: t.Ref(), Key: t.Key, Due: optISO(t.Due), Forecast: f.State}
			r.TargetSeconds, r.MissingSeconds, r.LeftSeconds, r.SlackSeconds, _ = forecastFields(f)
			rows = append(rows, r)
		}
		_, err := c.Stdout.Write(store.Indent(rows))
		return err
	}
	if len(open) == 0 {
		c.Print(out.Muted(`No deadlines or targets yet. Set one: tmr due <task> "05/12 18:00"  (or tmr due --all <when>)`))
		return nil
	}
	tbl := out.Table{Title: "Deadlines", Info: out.Muted(track.LanesText(track.Lanes(c.DB))), Columns: []out.Column{
		{Header: "ID", Align: out.Right},
		{Header: "Task", Max: 32, Flex: true},
		{Header: "Due", Align: out.Center, Drop: 3},
		{Header: "Missing", Align: out.Right, Drop: 2},
		{Header: "Left", Align: out.Right, Drop: 4},
		{Header: "Forecast"},
	}}
	for _, t := range open {
		f := plan[t]
		due, left, verdict := out.Muted("no deadline"), out.Dash(), out.Dash()
		if f.HasDue() {
			due, left, verdict = c.stamp(f.Due), track.Left(f, false), track.Verdict(f, false)
		}
		missing := out.Muted("no target")
		if f.HasTarget {
			missing = track.Missing(t, cfg, c.Now, false)
		}
		tbl.Rows = append(tbl.Rows, []string{out.Muted(t.Ref()), t.Key, due, missing, left, verdict})
	}
	if notes := track.PlanNotes(plan, cfg); len(notes) > 0 {
		tbl.Footer = [][2]string{notesLine(notes)}
	}
	c.Print(tbl.Render(c.Term()))
	return nil
}

func cmdDue(c *Ctx) error {
	cfg := c.Cfg()
	if c.B("all") {
		return setAll(c, true)
	}
	if c.S("status") != "" {
		return fail.New("--status only works together with --all")
	}
	if len(c.Args) == 0 {
		if c.B("clear") {
			return fail.New("Say which task, or use --all to clear every deadline")
		}
		return listPlan(c)
	}
	task, err := track.Require(c.DB, c.Args[0])
	if err != nil {
		return err
	}
	text := strings.TrimSpace(strings.Join(c.Args[1:], " "))
	if c.B("clear") {
		if text != "" {
			return fail.New("Give a deadline or --clear, not both")
		}
		task.Due = time.Time{}
		c.Dirty = true
		c.Print(out.Good("✔") + " Cleared the deadline of " + track.Name(task))
		return nil
	}
	if text == "" {
		if task.Due.IsZero() {
			c.Print(out.Muted(`"` + task.Key + `" has no deadline. Set one: tmr due ` + task.Ref() + ` "05/12 18:00"`))
			return nil
		}
		c.Print(track.Name(task) + " is due " + c.stamp(task.Due))
		c.printPlan(task)
		return nil
	}
	at, err := when.ParseDue(text, c.Now, cfg.DateFormat)
	if err != nil {
		return err
	}
	task.Due = at
	c.Dirty = true
	rel := out.Muted("(in " + when.Span(at.Sub(c.Now)) + ")")
	if !at.After(c.Now) {
		rel = out.Bad("(" + when.Span(c.Now.Sub(at)) + " ago)")
	}
	c.Print(out.Good("✔") + " " + track.Name(task) + " is due " + out.Bold(c.stamp(at)) + " " + rel)
	c.printPlan(task)
	if _, ok := track.Target(task, cfg); !ok && task.Status() != model.Finished {
		c.Print(out.Muted("  Set a target to know if it fits: tmr config threshold 8h (every task) or tmr target " + task.Ref() + " 4h"))
	}
	return nil
}

func (c *Ctx) printPlan(t *model.Task) {
	if l := track.PlanLine(c.DB, t, c.Now); l != "" {
		c.Print(l)
	}
}

func cmdTarget(c *Ctx) error {
	cfg := c.Cfg()
	if c.B("all") {
		return setAll(c, false)
	}
	if c.S("status") != "" {
		return fail.New("--status only works together with --all")
	}
	if len(c.Args) == 0 {
		if c.B("clear") {
			return fail.New("Say which task, or use --all to clear every own target")
		}
		return listPlan(c)
	}
	task, err := track.Require(c.DB, c.Args[0])
	if err != nil {
		return err
	}
	if len(c.Args) > 2 {
		return fail.New("Too many arguments. Use: tmr target <task> <time>, e.g. tmr target api 12h")
	}
	fallback := "no target (no threshold is set)"
	if cfg.Threshold != "" {
		fallback = "the threshold (" + cfg.Threshold + ")"
	}
	describe := func() string {
		return out.Muted("· tracked "+short(task.Total(c.Now, nil))+" · missing") + " " + track.Missing(task, cfg, c.Now, false)
	}
	if c.B("clear") {
		if len(c.Args) > 1 {
			return fail.New("Give a target or --clear, not both")
		}
		task.Estimate = 0
		c.Dirty = true
		c.Print(out.Good("✔") + " " + track.Name(task) + " uses " + fallback + " again")
		return nil
	}
	if len(c.Args) == 1 {
		if task.Estimate == 0 {
			line := track.Name(task) + " uses " + fallback
			if cfg.Threshold != "" {
				line += " " + describe()
			}
			c.Print(line, out.Muted("  Give it its own: tmr target "+task.Ref()+" 12h"))
		} else {
			c.Print(track.Name(task) + " has its own target " + out.Bold(short(task.Estimate)) + " " + describe())
		}
		if !task.Due.IsZero() {
			c.printPlan(task)
		}
		return nil
	}
	goal, err := track.ParseTarget(c.Args[1])
	if err != nil {
		return err
	}
	task.Estimate = goal
	c.Dirty = true
	c.Print(out.Good("✔") + " " + track.Name(task) + " now has its own target " + out.Bold(short(goal)) + " " + describe())
	if !task.Due.IsZero() {
		c.printPlan(task)
	}
	return nil
}
