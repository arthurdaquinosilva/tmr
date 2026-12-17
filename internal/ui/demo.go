package ui

import (
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// DemoDB is a made-up week of work, as of now, for tmr ui --demo, the tests
// and the screenshots.
func DemoDB(now time.Time) *model.DB {
	db := model.New()
	db.Config.Rate = 80
	today := when.StartOfDay(now)
	// span is a session on a day before today, from a clock time for a while.
	span := func(daysAgo, h, m int, d time.Duration) model.Session {
		day := when.AddDays(today, -daysAgo)
		start := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, now.Location())
		return model.Session{Start: start, End: start.Add(d)}
	}
	ago := func(from, to time.Duration) model.Session {
		s := model.Session{Start: now.Add(-from)}
		if to > 0 {
			s.End = now.Add(-to)
		}
		return s
	}
	at := func(days, h int) time.Time {
		d := when.AddDays(today, days)
		return time.Date(d.Year(), d.Month(), d.Day(), h, 0, 0, 0, now.Location())
	}
	const h, m = time.Hour, time.Minute
	add := func(key, desc string, tags []string, sessions ...model.Session) *model.Task {
		created := now.Add(-2 * h)
		if len(sessions) > 0 {
			created = sessions[0].Start
		}
		t := model.NewTask(key, created)
		t.Description, t.Tags, t.Sessions = desc, tags, sessions
		return db.Add(t)
	}

	t := add("Checkout API", "idempotent payment retries", []string{"acme", "billable"},
		span(3, 9, 5, 3*h+10*m), span(2, 9, 20, 2*h+40*m), span(1, 13, 30, 3*h+25*m), ago(2*h+50*m, 96*m), ago(47*m+12*time.Second, 0))
	t.Due, t.Estimate = at(2, 18), 16*h
	t = add("Design review", "new onboarding flow", []string{"acme"}, span(2, 14, 0, 85*m), ago(95*m, 48*m))
	t.Due, t.Estimate = at(1, 12), 6*h
	t = add("Search index", "move to incremental updates", []string{"internal"}, span(4, 10, 0, 4*h), span(3, 13, 30, 2*h+45*m), span(1, 9, 0, 3*h+50*m))
	t.Due, t.Estimate = at(3, 18), 30*h
	add("Code reviews", "", []string{"internal"}, span(4, 15, 10, 55*m), span(2, 16, 0, 70*m), span(1, 17, 15, 35*m))
	t = add("Write release notes", "for 2.0", []string{"internal"})
	t.Due, t.Estimate = at(5, 17), 2*h
	t = add("Invoice template", "PDF export and totals", []string{"acme", "billable"}, span(5, 9, 0, 3*h+30*m), span(4, 14, 10, 50*m))
	t.Due, t.Estimate, t.FinishedAt = at(-3, 18), 4*h, t.Sessions[1].End
	t = add("Login bug", "session cookie lost on Safari", []string{"globex", "billable"}, span(3, 16, 30, 95*m))
	t.FinishedAt = t.Sessions[0].End
	t.Adjustments = []model.Adjustment{{D: 20 * m, At: t.Sessions[0].End, Note: "call with the customer"}}
	return db
}
