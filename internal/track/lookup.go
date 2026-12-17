// Package track is what tmr does with its data, shared by the commands and by
// tmr ui: finding tasks, filtering and sorting them, forecasting deadlines,
// and the actions that change them (start, pause, finish…), each returning
// the lines that say what it did.
package track

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// reID is a task id as people type it: t3, T3.
var reID = regexp.MustCompile(`(?i)^t(\d{1,9})$`)

var reSpace = regexp.MustCompile(`\s+`)

func squash(s string) string { return reSpace.ReplaceAllString(strings.TrimSpace(s), " ") }

// TaskKey validates a new task's name.
func TaskKey(raw string) (string, error) {
	key := squash(raw)
	switch {
	case key == "":
		return "", fail.New("Task name cannot be empty")
	case reID.MatchString(key):
		return "", fail.New("No task has the id %q. Names like t1 are reserved for task ids.", key)
	case len([]rune(key)) > 200:
		return "", fail.New("Task name is too long (max 200 characters)")
	case strings.ContainsFunc(key, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return "", fail.New("Task name cannot contain control characters")
	}
	return key, nil
}

// Find looks a task up by id (t3) or by name, ignoring case.
func Find(db *model.DB, raw string) *model.Task {
	key := squash(raw)
	if g := reID.FindStringSubmatch(key); g != nil {
		id, _ := strconv.Atoi(g[1])
		if t := db.ByID(id); t != nil {
			return t
		}
	}
	if t := db.Get(key); t != nil {
		return t
	}
	for _, t := range db.Tasks {
		if strings.EqualFold(t.Key, key) {
			return t
		}
	}
	return nil
}

// editDistance is the Levenshtein distance, for "did you mean".
func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			sub := 1
			if a[i-1] == b[j-1] {
				sub = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+sub)
		}
		prev = cur
	}
	return prev[len(b)]
}

// Similar lists names close to word: containing it, contained in it, or a
// typo away; closest first, at most n.
func Similar(word string, names []string, n int) []string {
	w := []rune(strings.ToLower(word))
	typo := max(1, min(3, len(w)/3))
	type near struct {
		name string
		dist int
	}
	var out []near
	for _, name := range names {
		l := strings.ToLower(name)
		if l == string(w) {
			continue
		}
		d := editDistance(w, []rune(l))
		if d <= typo || (len(w) >= 3 && (strings.Contains(l, string(w)) || strings.Contains(string(w), l))) {
			out = append(out, near{name, d})
		}
	}
	slices.SortStableFunc(out, func(a, b near) int { return a.dist - b.dist })
	var names2 []string
	for i := 0; i < len(out) && i < n; i++ {
		names2 = append(names2, out[i].name)
	}
	return names2
}

// Keys are every task's name.
func Keys(db *model.DB) []string {
	keys := make([]string, len(db.Tasks))
	for i, t := range db.Tasks {
		keys[i] = t.Key
	}
	return keys
}

// Require finds a task, or explains that there is none, suggesting names.
func Require(db *model.DB, raw string) (*model.Task, error) {
	if t := Find(db, raw); t != nil {
		return t, nil
	}
	key, err := TaskKey(raw)
	if err != nil {
		return nil, err
	}
	hint := ""
	if similar := Similar(key, Keys(db), 3); len(similar) > 0 {
		var parts []string
		for _, s := range similar {
			parts = append(parts, strconv.Quote(s)+" ("+Find(db, s).Ref()+")")
		}
		hint = " Did you mean " + strings.Join(parts, ", ") + "?"
	}
	return nil, fail.New("No task named %q.%s", key, hint)
}

// ImplicitRunning is the one running task, for a command given no task.
func ImplicitRunning(db *model.DB, verb string) (*model.Task, error) {
	running := db.ByStatus(model.Running)
	switch len(running) {
	case 1:
		return running[0], nil
	case 0:
		return nil, fail.New("Nothing is running. Tell me which task to %s: tmr %s <task>", verb, verb)
	}
	var names []string
	for _, t := range running {
		names = append(names, strconv.Quote(t.Key))
	}
	return nil, fail.New("%d tasks are running (%s). Tell me which one: tmr %s <task>", len(running), strings.Join(names, ", "), verb)
}

// ───────────────────────── tags ─────────────────────────

func validTag(tag string) bool {
	r := []rune(tag)
	if len(r) == 0 || len(r) > 40 || !(unicode.IsLetter(r[0]) || r[0] == '_') {
		return false
	}
	for _, c := range r[1:] {
		if !(unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune("_:./-", c)) {
			return false
		}
	}
	return true
}

// ParseTag validates a tag typed with or without its +.
func ParseTag(raw string) (string, error) {
	tag := strings.TrimPrefix(strings.TrimSpace(raw), "+")
	if !validTag(tag) {
		return "", fail.New("Invalid tag %q. Tags start with a letter and use letters, digits, _ : . / - (up to 40), e.g. +clientA", raw)
	}
	return tag, nil
}

// SplitTags splits typed words into tags (+word) and the rest, the description.
func SplitTags(words []string) (tags []string, description string, err error) {
	var rest []string
	for _, w := range strings.Fields(strings.Join(words, " ")) {
		r := []rune(w)
		if len(r) > 1 && r[0] == '+' && (unicode.IsLetter(r[1]) || r[1] == '_') {
			tag, err := ParseTag(w)
			if err != nil {
				return nil, "", err
			}
			tags = append(tags, tag)
		} else {
			rest = append(rest, w)
		}
	}
	return tags, strings.Join(rest, " "), nil
}

// ───────────────────────── filters ─────────────────────────

// Matcher selects tasks by a pattern: +tag, an id (t3), a glob with *, or a
// piece of the name, ignoring case. "" and "all" match everything.
func Matcher(pattern string) (func(*model.Task) bool, error) {
	switch {
	case pattern == "" || pattern == "all":
		return func(*model.Task) bool { return true }, nil
	case strings.HasPrefix(pattern, "+"):
		tag, err := ParseTag(pattern)
		if err != nil {
			return nil, err
		}
		return func(t *model.Task) bool { return t.HasTag(tag) }, nil
	case reID.MatchString(pattern):
		id, _ := strconv.Atoi(reID.FindStringSubmatch(pattern)[1])
		return func(t *model.Task) bool { return t.ID == id }, nil
	case strings.Contains(pattern, "*"):
		parts := strings.Split(pattern, "*")
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		re := regexp.MustCompile("(?is)^" + strings.Join(parts, ".*") + "$")
		return func(t *model.Task) bool { return re.MatchString(t.Key) }, nil
	}
	lower := strings.ToLower(pattern)
	return func(t *model.Task) bool { return strings.Contains(strings.ToLower(t.Key), lower) }, nil
}

// ParseStatuses reads a list like "running,paused"; "" is no filter (nil).
func ParseStatuses(list string) ([]string, error) {
	if list == "" {
		return nil, nil
	}
	var out []string
	for _, s := range strings.Split(list, ",") {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		if !slices.Contains(model.Statuses, s) {
			return nil, fail.New("Unknown status %q. Use: %s", s, strings.Join(model.Statuses, ", "))
		}
		out = append(out, s)
	}
	return out, nil
}

// RangeFlags are the options that pick a stretch of time.
type RangeFlags struct {
	Today, Week, Month bool
	Last, Since, Until string
}

// Any reports whether a range was asked for.
func (f RangeFlags) Any() bool {
	return f.Today || f.Week || f.Month || f.Last != "" || f.Since != "" || f.Until != ""
}

// ParseRange turns range options into a Range; nil when none was given.
func ParseRange(f RangeFlags, now time.Time, dateFormat string) (*model.Range, error) {
	var kinds []string
	for _, k := range []struct {
		on   bool
		name string
	}{{f.Today, "--today"}, {f.Week, "--week"}, {f.Month, "--month"}, {f.Last != "", "--last"}, {f.Since != "" || f.Until != "", "--since/--until"}} {
		if k.on {
			kinds = append(kinds, k.name)
		}
	}
	if len(kinds) > 1 {
		return nil, fail.New("Use only one of %s", strings.Join(kinds, ", "))
	}
	switch {
	case f.Today:
		return &model.Range{From: when.StartOfDay(now), Label: "today"}, nil
	case f.Week:
		from, _ := when.ParseDay("week", now, dateFormat)
		return &model.Range{From: from, Label: "this week"}, nil
	case f.Month:
		from, _ := when.ParseDay("month", now, dateFormat)
		return &model.Range{From: from, Label: "this month"}, nil
	case f.Last != "":
		d, err := when.ParseDuration(f.Last)
		if err != nil {
			return nil, err
		}
		return &model.Range{From: now.Add(-d), Label: "last " + f.Last}, nil
	case f.Since == "" && f.Until == "":
		return nil, nil
	}
	r := &model.Range{}
	var labels []string
	show := func(t time.Time, exact bool) string {
		s := when.Date(t, dateFormat, false)
		if exact {
			s += " " + when.Time(t)
		}
		return s
	}
	if f.Since != "" {
		t, exact, err := when.ParseBound(f.Since, now, dateFormat)
		if err != nil {
			return nil, err
		}
		r.From = t
		labels = append(labels, "since "+show(t, exact))
	}
	if f.Until != "" {
		t, exact, err := when.ParseBound(f.Until, now, dateFormat)
		if err != nil {
			return nil, err
		}
		r.To = t
		shown := t
		if !exact { // a day means up to its end
			r.To = when.AddDays(t, 1)
		}
		labels = append(labels, "until "+show(shown, exact))
	}
	if !r.From.IsZero() && !r.To.IsZero() && !r.To.After(r.From) {
		return nil, fail.New("--until must be after --since")
	}
	r.Label = strings.Join(labels, " ")
	return r, nil
}

// Sorts are the orders a list can take.
var Sorts = []string{"status", "recent", "name", "time"}

// Filter picks tasks for a report, an export or a deletion.
type Filter struct {
	Pattern  string
	Statuses []string
	Range    *model.Range
	Sort     string // status (default), recent, name or time
	ByStart  bool   // match tasks that started in the range, not those with time in it
}

// Select lists the tasks the filter matches, sorted.
func Select(db *model.DB, now time.Time, f Filter) ([]*model.Task, error) {
	match, err := Matcher(f.Pattern)
	if err != nil {
		return nil, err
	}
	var tasks []*model.Task
	for _, t := range db.Tasks {
		if !match(t) || (f.Statuses != nil && !slices.Contains(f.Statuses, t.Status())) {
			continue
		}
		// Reports want tasks with time inside the range; delete wants tasks that
		// started in it, so an old task worked on today is never caught by rm --today.
		if f.ByStart && !t.StartedIn(f.Range) || !f.ByStart && !t.ActiveIn(now, f.Range) {
			continue
		}
		tasks = append(tasks, t)
	}
	if err := SortTasks(tasks, f.Sort, now, f.Range); err != nil {
		return nil, err
	}
	return tasks, nil
}

// SortTasks orders tasks by status (running first, then most recent), most
// recent activity, name, or time tracked in the range.
func SortTasks(tasks []*model.Task, by string, now time.Time, r *model.Range) error {
	switch by {
	case "", "status":
		model.SortStatus(tasks, now)
	case "recent":
		slices.SortStableFunc(tasks, func(a, b *model.Task) int { return b.LastActivity(now).Compare(a.LastActivity(now)) })
	case "name":
		slices.SortStableFunc(tasks, func(a, b *model.Task) int {
			return cmp.Or(strings.Compare(strings.ToLower(a.Key), strings.ToLower(b.Key)), strings.Compare(a.Key, b.Key))
		})
	case "time":
		slices.SortStableFunc(tasks, func(a, b *model.Task) int { return cmp.Compare(b.Total(now, r), a.Total(now, r)) })
	default:
		return fail.New("Unknown sort %q. Use: %s", by, strings.Join(Sorts, ", "))
	}
	return nil
}
