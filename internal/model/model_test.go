package model

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 21, 9, 0, 0, 0, time.Local)

func at(minutes int) time.Time { return t0.Add(time.Duration(minutes) * time.Minute) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestLifecycle(t *testing.T) {
	task := NewTask("api", t0)
	want := func(status string) {
		t.Helper()
		if task.Status() != status {
			t.Fatalf("%s, want %s", task.Status(), status)
		}
	}
	start := func(m int) { t.Helper(); _, err := task.Start(at(m), at(m)); must(t, err) }
	pause := func(m int) { t.Helper(); _, err := task.Pause(at(m), at(m)); must(t, err) }
	want(Idle)
	start(0)
	want(Running)
	pause(10)
	want(Paused)
	start(20)
	must(t, task.Finish(at(25), at(25)))
	want(Finished)
	if got := task.Total(at(60), nil); got != 15*time.Minute {
		t.Errorf("total %v", got)
	}
	start(30) // reopens it
	want(Running)
	if got := task.Total(at(40), nil); got != 25*time.Minute {
		t.Errorf("total %v", got)
	}
	_, err := task.Cancel()
	must(t, err)
	if got := task.Total(at(60), nil); got != 15*time.Minute {
		t.Errorf("total after cancel %v", got)
	}
}

func TestInvalidChangesFail(t *testing.T) {
	task := NewTask("api", t0)
	fails := func(want string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %q", err, want)
		}
	}
	_, err := task.Pause(t0, t0)
	fails("not running", err)
	_, err = task.Start(t0, t0)
	must(t, err)
	_, err = task.Start(t0, t0)
	fails("already running", err)
	_, err = task.Pause(at(-1), t0)
	fails("before the session started", err)
	_, err = task.Pause(at(9), at(5))
	fails("future", err)
	_, err = task.Pause(at(5), at(5))
	must(t, err)
	_, err = task.Start(at(1), at(10))
	fails("previous session ended", err)
	must(t, task.Finish(at(10), at(10)))
	fails("already finished", task.Finish(at(10), at(10)))
	must(t, task.Adjust(30*time.Minute, "", t0))
	fails("only has", task.Adjust(-36*time.Minute, "", t0))
}

func TestRangesClipSessions(t *testing.T) {
	task := NewTask("api", t0)
	task.Sessions = []Session{{Start: t0, End: at(60)}}
	if got := task.Total(at(90), &Range{From: at(30)}); got != 30*time.Minute {
		t.Errorf("%v from 30m on", got)
	}
	if got := task.Total(at(90), &Range{From: at(10), To: at(25)}); got != 15*time.Minute {
		t.Errorf("%v between", got)
	}
	if task.ActiveIn(at(90), &Range{From: at(61)}) {
		t.Error("active after it ended")
	}
}

func TestPlanDealsTasksToLanes(t *testing.T) {
	var tasks []*Task
	for range 3 { // each needs 4h, all due in 7h
		task := NewTask("x", t0)
		task.Due = t0.Add(7 * time.Hour)
		tasks = append(tasks, task)
	}
	states := func(lanes int) (s string) {
		plan := Plan(tasks, t0, func(a, b time.Time) time.Duration { return b.Sub(a) },
			func(*Task) (time.Duration, bool) { return 4 * time.Hour, true }, lanes)
		for _, task := range tasks {
			s += plan[task].State + " "
		}
		return s
	}
	for lanes, want := range map[int]string{1: "on-track at-risk at-risk ", 2: "on-track on-track at-risk ", 3: "on-track on-track on-track "} {
		if got := states(lanes); got != want {
			t.Errorf("%d lanes: %s", lanes, got)
		}
	}
}
