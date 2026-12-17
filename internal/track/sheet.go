package track

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// MaxDayColumns is the most days a timesheet shows one by one; over it, it
// has a column per week.
const MaxDayColumns = 14

var weekdayNames = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// Bucket is a column of a timesheet: a day or a week, cut to the range.
type Bucket struct {
	Start, End time.Time
	Day        time.Time // the day (or the week's Monday) it is
	Weekend    bool
	Label      string // "Tue 01/12", "wk 01/12"
	Short      string // "Tu 01", "01/12"
}

// SheetRow is a task's (or a tag's) time in each bucket.
type SheetRow struct {
	Task  *model.Task // nil in a sheet by tag
	Tag   string      // with Task nil: "" is "(no tag)"
	Label string
	Cells []time.Duration
	Total time.Duration
}

// Sheet is where the time went over a period: rows × buckets.
type Sheet struct {
	ByTag   bool
	Unit    string // day or week
	Range   *model.Range
	Tasks   []*model.Task
	Buckets []Bucket
	Rows    []SheetRow
	Totals  []time.Duration // each task counted once, even under several tags
	Total   time.Duration
}

func buckets(r *model.Range, now time.Time, cfg model.Config, tasks []*model.Task) (string, []Bucket) {
	from := r.From
	if from.IsZero() {
		from = now
		for _, t := range tasks {
			if fa := t.FirstActivity(); fa.Before(from) {
				from = fa
			}
		}
	}
	to := r.To
	if to.IsZero() {
		to = now
	}
	var days []time.Time
	for d := when.StartOfDay(from); d.Before(to); d = when.AddDays(d, 1) {
		days = append(days, d)
		if len(days) > 10000 { // a century of days is enough
			break
		}
	}
	if len(days) == 0 {
		days = append(days, when.StartOfDay(from))
	}
	clip := func(a, b time.Time) (time.Time, time.Time) {
		if a.Before(from) {
			a = from
		}
		if b.After(to) {
			b = to
		}
		return a, b
	}
	var list []Bucket
	if len(days) <= MaxDayColumns {
		for _, d := range days {
			a, b := clip(d, when.AddDays(d, 1))
			wd := d.Weekday()
			list = append(list, Bucket{Start: a, End: b, Day: d, Weekend: wd == time.Saturday || wd == time.Sunday,
				Label: weekdayNames[wd] + " " + when.Date(d, cfg.DateFormat, false),
				Short: weekdayNames[wd][:2] + " " + fmt.Sprintf("%02d", d.Day())})
		}
		return "day", list
	}
	monday, _ := when.ParseDay("week", from, cfg.DateFormat)
	for w := monday; w.Before(to); w = when.AddDays(w, 7) {
		first := w
		if s := when.StartOfDay(from); first.Before(s) {
			first = s
		}
		label := when.Date(first, cfg.DateFormat, false)
		a, b := clip(w, when.AddDays(w, 7))
		list = append(list, Bucket{Start: a, End: b, Day: w, Label: "wk " + label, Short: label})
	}
	return "week", list
}

// MakeSheet works out a timesheet of the tasks filter selects over its range
// (this week when it has none), by task or by tag.
func MakeSheet(db *model.DB, now time.Time, f Filter, byTag bool) (*Sheet, error) {
	if f.Range == nil {
		from, _ := when.ParseDay("week", now, db.Config.DateFormat)
		f.Range = &model.Range{From: from, Label: "this week"}
	}
	if f.Sort == "" {
		f.Sort = "name"
	}
	tasks, err := Select(db, now, f)
	if err != nil {
		return nil, err
	}
	unit, list := buckets(f.Range, now, db.Config, tasks)
	cells := func(t *model.Task) []time.Duration {
		out := make([]time.Duration, len(list))
		for i, b := range list {
			if b.End.After(b.Start) {
				out[i] = t.Total(now, &model.Range{From: b.Start, To: b.End})
			}
		}
		return out
	}
	byTask := map[*model.Task][]time.Duration{}
	for _, t := range tasks {
		byTask[t] = cells(t)
	}
	var rows []SheetRow
	if !byTag {
		for _, t := range tasks {
			rows = append(rows, SheetRow{Task: t, Label: t.Key, Cells: byTask[t]})
		}
	} else {
		groups := map[string]*SheetRow{}
		var order []string
		for _, t := range tasks {
			tags := t.Tags
			if len(tags) == 0 {
				tags = []string{""}
			}
			for _, g := range tags {
				id := strings.ToLower(g)
				row := groups[id]
				if row == nil {
					label := "+" + g
					if g == "" {
						label = "(no tag)"
					}
					row = &SheetRow{Tag: g, Label: label, Cells: make([]time.Duration, len(list))}
					groups[id] = row
					order = append(order, id)
				}
				for i, d := range byTask[t] {
					row.Cells[i] += d
				}
			}
		}
		for _, id := range order {
			rows = append(rows, *groups[id])
		}
		slices.SortStableFunc(rows, func(a, b SheetRow) int {
			if (a.Tag == "") != (b.Tag == "") {
				if a.Tag == "" {
					return 1
				}
				return -1
			}
			return cmp.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
		})
	}
	var kept []SheetRow
	for _, r := range rows {
		for _, d := range r.Cells {
			r.Total += d
		}
		if r.Total != 0 {
			kept = append(kept, r)
		}
	}
	totals := make([]time.Duration, len(list))
	for _, t := range tasks {
		for i, d := range byTask[t] {
			totals[i] += d
		}
	}
	// Weekends only show when someone worked them.
	var keep []int
	for i, b := range list {
		if !b.Weekend || totals[i] != 0 {
			keep = append(keep, i)
		}
	}
	s := &Sheet{ByTag: byTag, Unit: unit, Range: f.Range, Tasks: tasks}
	for _, i := range keep {
		s.Buckets = append(s.Buckets, list[i])
		s.Totals = append(s.Totals, totals[i])
		s.Total += totals[i]
	}
	for _, r := range kept {
		c := make([]time.Duration, 0, len(keep))
		for _, i := range keep {
			c = append(c, r.Cells[i])
		}
		r.Cells = c
		s.Rows = append(s.Rows, r)
	}
	return s, nil
}

// TagGroup is a tag's tasks and time, for the report by tag.
type TagGroup struct {
	Tag     string // "" is the tasks without a tag
	Tasks   int
	Running int
	D       time.Duration
}

// ByTag groups tasks by tag: a task with several tags counts in each.
func ByTag(tasks []*model.Task, now time.Time, r *model.Range, round time.Duration) (groups []TagGroup, total time.Duration) {
	at := map[string]int{}
	for _, t := range tasks {
		d := when.RoundUp(t.Total(now, r), round)
		total += d
		tags := t.Tags
		if len(tags) == 0 {
			tags = []string{""}
		}
		for _, g := range tags {
			id := strings.ToLower(g)
			i, ok := at[id]
			if !ok {
				i = len(groups)
				at[id] = i
				groups = append(groups, TagGroup{Tag: g})
			}
			groups[i].Tasks++
			if t.Status() == model.Running {
				groups[i].Running++
			}
			groups[i].D += d
		}
	}
	slices.SortStableFunc(groups, func(a, b TagGroup) int {
		if (a.Tag == "") != (b.Tag == "") {
			if a.Tag == "" {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(b.D, a.D), strings.Compare(a.Tag, b.Tag))
	})
	return groups, total
}
