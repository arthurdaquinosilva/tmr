package track

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// Threshold is the hours every task should get; 0 is none.
func Threshold(cfg model.Config) time.Duration {
	if cfg.Threshold == "" {
		return 0
	}
	d, _ := when.ParseDuration(cfg.Threshold)
	return d
}

// Target is the hours this task should get: its own target, else the
// threshold; ok is false when there is neither.
func Target(t *model.Task, cfg model.Config) (time.Duration, bool) {
	if t != nil && t.Estimate > 0 {
		return t.Estimate, true
	}
	th := Threshold(cfg)
	return th, th > 0
}

// Reached reports whether d reaches the task's target.
func Reached(d time.Duration, cfg model.Config, t *model.Task) bool {
	goal, ok := Target(t, cfg)
	return ok && d >= goal
}

// Lanes is how many tasks forecasts assume are worked at once: the parallel
// setting, or with auto the timers running now (at least one).
func Lanes(db *model.DB) int {
	if p := db.Config.Parallel; p != "auto" {
		n, _ := strconv.Atoi(p)
		return max(1, n)
	}
	return max(1, len(db.ByStatus(model.Running)))
}

// Plan forecasts every task with a deadline or a target, counting only the
// work hours when they are set.
func Plan(db *model.DB, now time.Time) map[*model.Task]*model.Forecast {
	cfg := db.Config
	return model.Plan(db.Tasks, now,
		func(a, b time.Time) time.Duration { return when.WorkTime(a, b, cfg.WorkHours) },
		func(t *model.Task) (time.Duration, bool) { return Target(t, cfg) }, Lanes(db))
}

// Planned are the unfinished tasks in plan, in the order the forecast works
// them: earliest deadline first, then those with only a target.
func Planned(db *model.DB, plan map[*model.Task]*model.Forecast) []*model.Task {
	var open []*model.Task
	for _, t := range db.Tasks {
		if plan[t] != nil && t.FinishedAt.IsZero() {
			open = append(open, t)
		}
	}
	slices.SortStableFunc(open, func(a, b *model.Task) int {
		switch {
		case a.Due.IsZero() && b.Due.IsZero():
			return 0
		case a.Due.IsZero():
			return 1
		case b.Due.IsZero():
			return -1
		}
		return a.Due.Compare(b.Due)
	})
	return open
}

// LanesText is the forecast's assumption: "one at a time", "4 at once".
func LanesText(n int) string {
	if n > 1 {
		return fmt.Sprintf("%d at once", n)
	}
	return "one at a time"
}

// HasPlan reports whether the task has a deadline or a target.
func HasPlan(t *model.Task, cfg model.Config) bool {
	_, ok := Target(t, cfg)
	return !t.Due.IsZero() || ok
}

func paint(plain bool, f func(string) string, s string) string {
	if plain {
		return s
	}
	return f(s)
}

// Short is a span without its zero tail: "8h", "4h 30m".
func Short(d time.Duration) string {
	s := when.Span(d)
	for _, z := range []string{" 00h", " 00m"} {
		s = strings.TrimSuffix(s, z)
	}
	return s
}

// Missing is what the task still needs to reach its target: "2h 50m",
// "✔ reached", "9h 00m of 12h" for a task with its own target, or — without one.
func Missing(t *model.Task, cfg model.Config, now time.Time, plain bool) string {
	goal, ok := Target(t, cfg)
	if !ok {
		return paint(plain, out.Muted, "—")
	}
	left := goal - t.Total(now, nil)
	own := ""
	if t.Estimate > 0 && t.Estimate != Threshold(cfg) {
		own = " of " + Short(goal)
	}
	if left <= 0 {
		if plain {
			return "✔ reached" + own
		}
		return out.Good("✔ reached") + out.Muted(own)
	}
	return when.Compact(left) + paint(plain, out.Muted, own)
}

// Verdict says whether a task fits: "✔ fits", "⚑ won't fit (1h short)",
// "⚑ won't fit: tasks due first need 6h (one at a time)", "⚑ overdue 2h"…
func Verdict(f *model.Forecast, plain bool) string {
	switch f.State {
	case model.OnTrack:
		return paint(plain, out.Good, "✔ fits")
	case model.Open:
		return paint(plain, out.Muted, "no target")
	case model.AtRisk:
		// It would fit on its own: the tasks due before it take the time, given
		// how many tasks the forecast works at once. Say which.
		if f.Before > 0 && f.Available-f.Remaining >= 0 {
			return paint(plain, out.Bad, fmt.Sprintf("⚑ won't fit: tasks due first need %s (%s)", when.Span(f.Before), LanesText(f.Lanes)))
		}
		extra := ""
		if f.Before > 0 {
			extra = ", " + LanesText(f.Lanes)
		}
		return paint(plain, out.Bad, fmt.Sprintf("⚑ won't fit (%s short%s)", when.Span(-f.Slack), extra))
	case model.Overdue:
		return paint(plain, out.Bad, "⚑ overdue "+when.Span(-f.Left))
	case model.OnTime:
		return paint(plain, out.Done, "done on time")
	case model.Late:
		return paint(plain, out.Late, "done "+when.Span(f.LateBy)+" late")
	case model.NoDue:
		if f.Remaining > 0 {
			return when.Compact(f.Remaining) + " missing"
		}
		return paint(plain, out.Good, "✔ target reached")
	}
	return ""
}

// Left is the working time until the deadline, or — when there is none.
func Left(f *model.Forecast, plain bool) string {
	if f == nil || !f.HasAvailable || f.State == model.Overdue {
		return paint(plain, out.Muted, "—")
	}
	return when.Span(f.Available)
}

// ShortVerdict is Verdict without the reason a task won't fit, which tmr due
// gives.
func ShortVerdict(f *model.Forecast) string {
	if f.State == model.AtRisk {
		return out.Bad("⚑ won't fit")
	}
	return Verdict(f, false)
}

// Summary is one line with the numbers behind a verdict:
// "9h 00m missing · 20h 00m left · ✔ fits".
func Summary(f *model.Forecast) string {
	var parts []string
	if f.HasTarget && f.HasDue() && f.State != model.OnTime && f.State != model.Late {
		if f.Remaining > 0 {
			parts = append(parts, when.Compact(f.Remaining)+" missing")
		} else {
			parts = append(parts, "target reached")
		}
	}
	if f.HasAvailable && f.State != model.Overdue {
		parts = append(parts, when.Span(f.Available)+" left")
	}
	if len(parts) == 0 {
		return Verdict(f, false)
	}
	return out.Muted(strings.Join(parts, " · ")+" ·") + " " + Verdict(f, false)
}

// AtRisk counts the unfinished tasks that will miss, or missed, their deadline.
func AtRisk(plan map[*model.Task]*model.Forecast) int {
	n := 0
	for _, f := range plan {
		if model.Behind(f.State) {
			n++
		}
	}
	return n
}

// BehindNote is the ⚑ note for footers, or "".
func BehindNote(plan map[*model.Task]*model.Forecast) string {
	n := AtRisk(plan)
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("⚑ %d deadline%s at risk", n, plural(n))
}

// PlanNotes are the footer notes about a forecast: how many deadlines are at
// risk, what it assumed when that matters, and the work hours.
func PlanNotes(plan map[*model.Task]*model.Forecast, cfg model.Config) []string {
	var notes []string
	if b := BehindNote(plan); b != "" {
		notes = append(notes, out.Bad(b))
	}
	lanes, queued, ahead := 1, false, 0
	for _, f := range plan {
		lanes = f.Lanes
		if f.State == model.AtRisk && f.Before > 0 {
			queued = true
		}
		if f.State == model.OnTrack || f.State == model.AtRisk || f.State == model.Open {
			ahead++
		}
	}
	// Lanes only change anything when two or more deadlines are still ahead.
	switch {
	case ahead < 2:
	case lanes > 1:
		s := fmt.Sprintf("Forecast works %d tasks at once", lanes)
		if cfg.Parallel == "auto" {
			s += " (the timers running now)"
		}
		notes = append(notes, out.Muted(s))
	case queued:
		s := "Forecast works one task at a time"
		if cfg.Parallel != "auto" {
			s += " (parallel 1)"
		}
		notes = append(notes, out.Muted(s+" · several at once? tmr config parallel 2"))
	}
	if cfg.WorkHours != "" {
		notes = append(notes, out.Muted("Left counts "+cfg.WorkHours+" each day"))
	}
	return notes
}

// ParseTarget reads a target, which must be more than zero.
func ParseTarget(text string) (time.Duration, error) {
	d, err := when.ParseDuration(text)
	if err != nil {
		return 0, err
	}
	if d <= 0 {
		return 0, fail.New("The target must be greater than zero")
	}
	return d, nil
}

// ───────────────────────── text ─────────────────────────

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Count is "1 task", "3 tasks".
func Count(n int, noun string) string { return fmt.Sprintf("%d %s%s", n, noun, plural(n)) }

// Name is a task's name and id: "api (t1)".
func Name(t *model.Task) string { return out.Bold(t.Key) + " " + out.Muted("("+t.Ref()+")") }

// Dur is the classic duration, "00h 36m 08s", flagged ⚑ in red once it
// reaches the task's target, else green while running.
func Dur(d time.Duration, cfg model.Config, t *model.Task, running bool) string {
	text := when.Duration(d)
	switch {
	case Reached(d, cfg, t):
		return out.Bad(text + " ⚑")
	case running:
		return out.Good(text)
	}
	return text
}

// Stamp is a moment with its date, "04/12 09:05", or — for none.
func Stamp(t time.Time, cfg model.Config, plain bool) string {
	if t.IsZero() {
		return paint(plain, out.Muted, "—")
	}
	return when.Stamp(t, cfg.DateFormat)
}

// ClockOrDate is "09:05" today, "04/12 09:05" on another day.
func ClockOrDate(t, now time.Time, cfg model.Config) string {
	if when.StartOfDay(t).Equal(when.StartOfDay(now)) {
		return when.Time(t)
	}
	return when.Stamp(t, cfg.DateFormat)
}

// Tags is "+clientA +billable" in the tag colour, or "".
func Tags(t *model.Task, plain bool) string {
	var parts []string
	for _, g := range t.Tags {
		parts = append(parts, "+"+g)
	}
	text := strings.Join(parts, " ")
	if plain || text == "" {
		return text
	}
	return out.Tag(text)
}

// Money is an amount: "$80.00".
func Money(amount float64, cfg model.Config) string {
	return fmt.Sprintf("%s%.2f", cfg.Currency, amount)
}

// Amount is what d is worth at rate per hour.
func Amount(d time.Duration, rate float64) float64 { return d.Hours() * rate }

// Billing is the hourly rate and rounding for a report: flags win over settings.
func Billing(rateFlag, roundFlag string, cfg model.Config) (rate float64, round time.Duration, err error) {
	rate = cfg.Rate
	if rateFlag != "" {
		rate, err = strconv.ParseFloat(rateFlag, 64)
		if err != nil || rate < 0 || rate != rate {
			return 0, 0, fail.New("Invalid rate %q", rateFlag)
		}
	}
	spec := cfg.Round
	if roundFlag != "" {
		spec = roundFlag
	}
	if spec != "" {
		if round, err = when.ParseDuration(spec); err != nil {
			return 0, 0, err
		}
	}
	return rate, round, nil
}

// StatusCounts are "● 1 running", "‖ 2 paused"… for the statuses present.
func StatusCounts(tasks []*model.Task) []string {
	counts := map[string]int{}
	for _, t := range tasks {
		counts[t.Status()]++
	}
	var parts []string
	for _, s := range model.Statuses {
		if n := counts[s]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d %s", out.StatusIcon(s), n, s))
		}
	}
	return parts
}

// Today is the time tracked today and on how many tasks.
func Today(db *model.DB, now time.Time) (time.Duration, int) {
	r := &model.Range{From: when.StartOfDay(now)}
	var d time.Duration
	n := 0
	for _, t := range db.Tasks {
		if t.ActiveIn(now, r) {
			d += t.Total(now, r)
			n++
		}
	}
	return d, n
}
