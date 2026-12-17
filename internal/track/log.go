package track

import (
	"slices"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// LogLines are the lines about a task above its sessions: its description and
// tags, its dates, and its deadline and target with the forecast.
func LogLines(db *model.DB, t *model.Task, now time.Time) []string {
	cfg := db.Config
	var lines []string
	if t.Description != "" || len(t.Tags) > 0 {
		lines = append(lines, strings.TrimSpace(t.Description+"  "+Tags(t, false)))
	}
	stamp := func(v time.Time) string { return when.Stamp(v, cfg.DateFormat) }
	meta := []string{"created " + stamp(t.CreatedAt)}
	if first := t.FirstStart(); !first.IsZero() {
		meta = append(meta, "first started "+stamp(first))
		if p := t.LastPause(); !p.IsZero() {
			meta = append(meta, "last paused "+stamp(p))
		} else {
			meta = append(meta, "never paused")
		}
	} else {
		meta = append(meta, "not started yet")
	}
	meta = append(meta, Count(len(t.Sessions), "session"))
	if !t.FinishedAt.IsZero() {
		meta = append(meta, "finished "+stamp(t.FinishedAt))
	}
	lines = append(lines, out.Muted(strings.Join(meta, " · ")))
	if HasPlan(t, cfg) {
		f := Plan(db, now)[t]
		var parts []string
		if !t.Due.IsZero() {
			parts = append(parts, "due "+stamp(t.Due))
		}
		if f.HasTarget {
			own := ""
			if t.Estimate == 0 {
				own = " (threshold)"
			}
			parts = append(parts, "target "+when.Compact(f.Target)+own)
			if f.Remaining > 0 {
				parts = append(parts, when.Compact(f.Remaining)+" missing")
			} else {
				parts = append(parts, "target reached")
			}
		}
		line := out.Muted(strings.Join(parts, " · "))
		if !t.Due.IsZero() {
			var ft []string
			if f.HasAvailable && f.State != model.Overdue {
				ft = append(ft, when.Span(f.Available)+" left")
			}
			ft = append(ft, Verdict(f, false))
			line += " " + out.Muted("·") + " " + strings.Join(ft, out.Muted(" · "))
		}
		lines = append(lines, line)
	}
	return lines
}

// Entry is a session or an adjustment, in time order, as tmr log lists them.
type Entry struct {
	At      time.Time
	Session *model.Session
	Adjust  *model.Adjustment
	N       int // 1-based number among its kind
}

// Entries are a task's sessions and adjustments in time order.
func Entries(t *model.Task) []Entry {
	var es []Entry
	for i := range t.Sessions {
		es = append(es, Entry{At: t.Sessions[i].Start, Session: &t.Sessions[i], N: i + 1})
	}
	for i := range t.Adjustments {
		es = append(es, Entry{At: t.Adjustments[i].At, Adjust: &t.Adjustments[i], N: i + 1})
	}
	slices.SortStableFunc(es, func(a, b Entry) int { return a.At.Compare(b.At) })
	return es
}
