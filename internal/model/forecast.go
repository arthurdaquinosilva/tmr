package model

import (
	"slices"
	"time"
)

// Forecast states.
const (
	OnTrack = "on-track" // the missing hours fit before the deadline
	AtRisk  = "at-risk"  // they don't
	Overdue = "overdue"  // the deadline passed, unfinished
	Open    = "open"     // a deadline but no target: nothing to forecast
	NoDue   = "no-due"   // a target but no deadline
	OnTime  = "on-time"  // finished before its deadline
	Late    = "late"     // finished after it
	Done    = "done"     // finished, no deadline
)

// Behind reports whether a state means a deadline is missed or about to be.
func Behind(state string) bool { return state == AtRisk || state == Overdue }

// Forecast says whether a task will make its deadline. Durations whose Has…
// flag is false are unknown (null in JSON).
type Forecast struct {
	State string
	Due   time.Time // zero without a deadline

	Target    time.Duration // the hours the task should get
	HasTarget bool
	Tracked   time.Duration
	Remaining time.Duration // what is missing to reach the target (HasTarget)
	Over      time.Duration // tracked beyond the target

	Left time.Duration // until the deadline, as the clock runs (HasDue)

	Available    time.Duration // working time until the deadline
	HasAvailable bool
	Before       time.Duration // work queued ahead of it in its lane
	Slack        time.Duration // Available - Before - Remaining; negative is that much short
	LateBy       time.Duration // finished this long after the deadline
	Lanes        int           // how many tasks the forecast assumed are worked at once
}

// HasDue reports whether the task has a deadline.
func (f *Forecast) HasDue() bool { return !f.Due.IsZero() }

// Plan works out a forecast for every task with a deadline or a target.
//
// Unfinished tasks with a deadline still ahead are worked earliest deadline
// first, starting now, in lanes tasks at once (1: one after another). Each goes
// to the lane that frees up first and needs what is missing to reach its target;
// a task without a target adds nothing. Overdue tasks are only flagged: their
// work doesn't count against later deadlines. available says how much working
// time lies between two moments; target gives the hours a task should get.
func Plan(tasks []*Task, now time.Time, available func(from, to time.Time) time.Duration,
	target func(*Task) (time.Duration, bool), lanes int) map[*Task]*Forecast {
	lanes = max(1, lanes)
	out := map[*Task]*Forecast{}
	var queue []*Forecast
	for _, t := range tasks {
		goal, hasGoal := target(t)
		if t.Due.IsZero() && !hasGoal {
			continue
		}
		f := &Forecast{Due: t.Due, Target: goal, HasTarget: hasGoal, Tracked: t.Total(now, nil), Lanes: lanes}
		if hasGoal {
			f.Remaining = max(0, goal-f.Tracked)
			f.Over = max(0, f.Tracked-goal)
		}
		if f.HasDue() {
			f.Left = f.Due.Sub(now)
		}
		out[t] = f
		switch {
		case !t.FinishedAt.IsZero() && !f.HasDue():
			f.State = Done
		case !t.FinishedAt.IsZero():
			f.LateBy = t.FinishedAt.Sub(f.Due)
			f.State = OnTime
			if f.LateBy > 0 {
				f.State = Late
			}
		case !f.HasDue():
			f.State = NoDue
		default:
			queue = append(queue, f)
		}
	}
	slices.SortStableFunc(queue, func(a, b *Forecast) int { return a.Due.Compare(b.Due) })
	load := make([]time.Duration, lanes) // work queued in each lane
	for _, f := range queue {
		// An overdue task is flagged on its own; its work doesn't push back every later deadline.
		if !f.Due.After(now) {
			f.State = Overdue
			continue
		}
		lane := 0
		for i := range load {
			if load[i] < load[lane] {
				lane = i
			}
		}
		f.Before = load[lane]
		load[lane] += f.Remaining
		f.Available, f.HasAvailable = available(now, f.Due), true
		f.Slack = f.Available - load[lane]
		switch {
		case !f.HasTarget && f.Slack < 0:
			f.State = AtRisk
		case !f.HasTarget:
			f.State = Open
		case f.Remaining == 0: // nothing left to do: it fits whatever comes first
			f.State = OnTrack
		case f.Slack < 0:
			f.State = AtRisk
		default:
			f.State = OnTrack
		}
	}
	return out
}
