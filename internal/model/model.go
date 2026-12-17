// Package model is tmr's data: tasks, their sessions and adjustments, the
// settings, and what follows from them (status, totals, deadline forecasts).
//
// A task's status is derived from its data, never stored, so it cannot drift
// out of sync: a task with an open session is running; else one with a finish
// time is finished; else one with sessions is paused; else it is idle.
package model

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// The statuses, in the order lists show them.
const (
	Running  = "running"
	Paused   = "paused"
	Idle     = "idle"
	Finished = "finished"
)

// Statuses lists every status in display order.
var Statuses = []string{Running, Paused, Idle, Finished}

// StatusOrder ranks statuses for sorting: running first, finished last.
var StatusOrder = map[string]int{Running: 0, Paused: 1, Idle: 2, Finished: 3}

// Session is a stretch of tracked time. End is zero while it runs.
type Session struct {
	Start, End time.Time
}

// Open reports whether the session is still running.
func (s Session) Open() bool { return s.End.IsZero() }

// Adjustment is time added (positive) or subtracted without a timer.
type Adjustment struct {
	D    time.Duration
	At   time.Time
	Note string
}

// Task is one thing whose time is tracked.
type Task struct {
	ID          int // shown as t1, t2…; never reused
	Key         string
	Description string
	Tags        []string // unique ignoring case, without the +
	CreatedAt   time.Time
	FinishedAt  time.Time     // zero unless finished
	Due         time.Time     // the deadline; zero for none
	Estimate    time.Duration // the task's own target; 0 to use the threshold
	Sessions    []Session
	Adjustments []Adjustment
}

// Ref is the short id people can type instead of the name: "t3".
func (t *Task) Ref() string { return "t" + strconv.Itoa(t.ID) }

// DB is the whole data file.
type DB struct {
	NextID int
	Tasks  []*Task // in the order they were added
	Config Config
}

// New is an empty DB with the default settings.
func New() *DB { return &DB{NextID: 1, Config: Defaults()} }

// Get finds a task by its exact key.
func (db *DB) Get(key string) *Task {
	for _, t := range db.Tasks {
		if t.Key == key {
			return t
		}
	}
	return nil
}

// ByID finds a task by its id.
func (db *DB) ByID(id int) *Task {
	for _, t := range db.Tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// Remove takes a task out of the DB.
func (db *DB) Remove(t *Task) {
	db.Tasks = slices.DeleteFunc(db.Tasks, func(x *Task) bool { return x == t })
}

// Add puts a new task in the DB and gives it the next id.
func (db *DB) Add(t *Task) *Task {
	db.Tasks = append(db.Tasks, t)
	db.AssignIDs()
	return t
}

// AssignIDs gives every task without a (unique) id the next free one, oldest
// task first. Ids are never reused: NextID only grows, so t3 keeps meaning
// the same task even after it is deleted.
func (db *DB) AssignIDs() {
	seen := map[int]bool{}
	var missing []*Task
	next := max(db.NextID, 1)
	for _, t := range db.Tasks {
		if t.ID > 0 && !seen[t.ID] {
			seen[t.ID] = true
			next = max(next, t.ID+1)
		} else {
			missing = append(missing, t)
		}
	}
	slices.SortStableFunc(missing, func(a, b *Task) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.Key, b.Key))
	})
	for _, t := range missing {
		t.ID = next
		next++
	}
	db.NextID = next
}

// ByStatus lists the tasks with one of the statuses, in DB order.
func (db *DB) ByStatus(statuses ...string) []*Task {
	var out []*Task
	for _, t := range db.Tasks {
		if slices.Contains(statuses, t.Status()) {
			out = append(out, t)
		}
	}
	return out
}

// NewTask is a task named key, created at now, with no time yet.
func NewTask(key string, now time.Time) *Task {
	return &Task{Key: key, CreatedAt: now, Tags: []string{}}
}

// Open is the running session, or nil.
func (t *Task) Open() *Session {
	if n := len(t.Sessions); n > 0 && t.Sessions[n-1].Open() {
		return &t.Sessions[n-1]
	}
	return nil
}

// Status derives the task's status from its data.
func (t *Task) Status() string {
	switch {
	case t.Open() != nil:
		return Running
	case !t.FinishedAt.IsZero():
		return Finished
	case len(t.Sessions) > 0:
		return Paused
	}
	return Idle
}

func notFuture(at, now time.Time) error {
	if at.After(now.Add(time.Second)) {
		return fail.New("That time is in the future")
	}
	return nil
}

// Start opens a session at at, reopening a finished task. It returns the
// status the task had before.
func (t *Task) Start(at, now time.Time) (before string, err error) {
	if s := t.Open(); s != nil {
		return "", fail.New("%q is already running (since %s)", t.Key, when.Time(s.Start))
	}
	if err := notFuture(at, now); err != nil {
		return "", err
	}
	if n := len(t.Sessions); n > 0 {
		last := t.Sessions[n-1]
		end := last.End
		if end.IsZero() {
			end = last.Start
		}
		if at.Before(end) {
			return "", fail.New("Can't start before the previous session ended (%s)", when.Time(end))
		}
	}
	before = t.Status()
	t.Sessions = append(t.Sessions, Session{Start: at})
	t.FinishedAt = time.Time{}
	return before, nil
}

// Pause closes the running session at at and returns it.
func (t *Task) Pause(at, now time.Time) (Session, error) {
	s := t.Open()
	if s == nil {
		return Session{}, fail.New("%q is not running (it's %s)", t.Key, t.Status())
	}
	if err := notFuture(at, now); err != nil {
		return Session{}, err
	}
	if at.Before(s.Start) {
		return Session{}, fail.New("Can't stop before the session started (%s)", when.Time(s.Start))
	}
	s.End = at
	return *s, nil
}

// Finish marks the task finished, closing its running session at at.
func (t *Task) Finish(at, now time.Time) error {
	if !t.FinishedAt.IsZero() {
		return fail.New("%q is already finished", t.Key)
	}
	if t.Open() != nil {
		if _, err := t.Pause(at, now); err != nil {
			return err
		}
		t.FinishedAt = at
		return nil
	}
	t.FinishedAt = now
	return nil
}

// Cancel throws away the running session (started by mistake) and returns it.
func (t *Task) Cancel() (Session, error) {
	s := t.Open()
	if s == nil {
		return Session{}, fail.New("%q has no running session to cancel", t.Key)
	}
	out := *s
	t.Sessions = t.Sessions[:len(t.Sessions)-1]
	return out, nil
}

// Adjust adds (or with a negative d subtracts) time without a timer. The
// total may not go below zero.
func (t *Task) Adjust(d time.Duration, note string, now time.Time) error {
	if total := t.Total(now, nil); total+d < 0 {
		return fail.New("Can't subtract %s, %q only has %s", when.Compact(-d), t.Key, when.Compact(total))
	}
	t.Adjustments = append(t.Adjustments, Adjustment{D: d, At: now, Note: note})
	return nil
}

// Range is a stretch of time to count in; a zero From or To leaves that end
// open. A nil *Range counts everything.
type Range struct {
	From, To time.Time
	Label    string // how footers name it: "today", "since 01/11"
}

// Contains reports whether t falls in the range: From inclusive, To exclusive.
func (r *Range) Contains(t time.Time) bool {
	return r == nil || ((r.From.IsZero() || !t.Before(r.From)) && (r.To.IsZero() || t.Before(r.To)))
}

// Dur is how much of the session lies in the range, counting a running one
// up to now.
func (s Session) Dur(now time.Time, r *Range) time.Duration {
	a, b := s.Start, s.End
	if b.IsZero() {
		b = now
	}
	if r != nil {
		if !r.From.IsZero() && r.From.After(a) {
			a = r.From
		}
		if !r.To.IsZero() && r.To.Before(b) {
			b = r.To
		}
	}
	return max(0, b.Sub(a))
}

// Total is the time tracked in the range: sessions (the part inside it) plus
// adjustments made inside it.
func (t *Task) Total(now time.Time, r *Range) time.Duration {
	var total time.Duration
	for _, s := range t.Sessions {
		total += s.Dur(now, r)
	}
	for _, a := range t.Adjustments {
		if r.Contains(a.At) {
			total += a.D
		}
	}
	return total
}

// ActiveIn reports whether anything happened on the task inside the range.
func (t *Task) ActiveIn(now time.Time, r *Range) bool {
	if r == nil {
		return true
	}
	for _, s := range t.Sessions {
		if s.Dur(now, r) > 0 {
			return true
		}
	}
	for _, a := range t.Adjustments {
		if r.Contains(a.At) {
			return true
		}
	}
	return false
}

// StartedIn reports whether the task's first activity lies in the range.
func (t *Task) StartedIn(r *Range) bool { return r.Contains(t.FirstActivity()) }

// FirstStart is when the task first ran; zero if it never did.
func (t *Task) FirstStart() time.Time {
	if len(t.Sessions) == 0 {
		return time.Time{}
	}
	return t.Sessions[0].Start
}

// LastPause is the end of the latest closed session; zero if there is none.
func (t *Task) LastPause() time.Time {
	for i := len(t.Sessions) - 1; i >= 0; i-- {
		if !t.Sessions[i].End.IsZero() {
			return t.Sessions[i].End
		}
	}
	return time.Time{}
}

// FirstActivity is the earliest of creation, the first session and the first
// adjustment.
func (t *Task) FirstActivity() time.Time {
	first := t.CreatedAt
	if len(t.Sessions) > 0 && t.Sessions[0].Start.Before(first) {
		first = t.Sessions[0].Start
	}
	if len(t.Adjustments) > 0 && t.Adjustments[0].At.Before(first) {
		first = t.Adjustments[0].At
	}
	return first
}

// LastActivity is now for a running task, else the latest of creation, the
// last session's end, the last adjustment and the finish.
func (t *Task) LastActivity(now time.Time) time.Time {
	if t.Open() != nil {
		return now
	}
	last := t.CreatedAt
	later := func(v time.Time) {
		if v.After(last) {
			last = v
		}
	}
	if n := len(t.Sessions); n > 0 {
		s := t.Sessions[n-1]
		if s.End.IsZero() {
			later(s.Start)
		} else {
			later(s.End)
		}
	}
	if n := len(t.Adjustments); n > 0 {
		later(t.Adjustments[n-1].At)
	}
	later(t.FinishedAt)
	return last
}

// HasTag reports whether the task has the tag, ignoring case.
func (t *Task) HasTag(tag string) bool {
	return slices.ContainsFunc(t.Tags, func(g string) bool { return strings.EqualFold(g, tag) })
}

// AddTags adds the tags the task does not have yet and returns those.
func (t *Task) AddTags(tags []string) []string {
	var added []string
	for _, g := range tags {
		if !t.HasTag(g) {
			t.Tags = append(t.Tags, g)
			added = append(added, g)
		}
	}
	return added
}

// SortStatus orders tasks running first, then by most recent activity.
func SortStatus(tasks []*Task, now time.Time) {
	slices.SortStableFunc(tasks, func(a, b *Task) int {
		return cmp.Or(StatusOrder[a.Status()]-StatusOrder[b.Status()], b.LastActivity(now).Compare(a.LastActivity(now)))
	})
}
