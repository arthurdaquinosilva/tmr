package ui

import "github.com/arthurdaquinosilva/tuikit/learn"

const learnIntro = "How tmr counts time, and what its numbers mean. Everything here works the same in the shell: each key runs the tmr command that tmr history lists."

var topics = []learn.Topic{
	{Title: "A timer is two dates", Source: "~/.config/tmr/db.json, sessions[].start and .end", Body: []string{
		"Starting a task writes down when; pausing it writes down when again. Nothing runs in between: no process, no daemon. The clock you see is the present minus the start, worked out each second.",
		"That is why you can quit this app, close the terminal or restart the computer and the timer still counts. It also counts while the computer sleeps. If you forgot to pause, press p and say when you stopped.",
	}},
	{Title: "Statuses", Source: "worked out from the sessions, never stored", Body: []string{
		"● running: the last session has no end. ‖ paused: it has one. ○ idle: there are no sessions, though time may have been added by hand. ✔ finished: you said so; starting it again reopens it.",
	}},
	{Title: "Session and total", Source: "tmr log <task>", Body: []string{
		"The session is the time since the last start. The total is every session, plus the time added by hand, minus the time subtracted. Those adjustments are entries of their own (a1, a2…), so the sessions stay as they happened.",
		"A report over a period counts only the part of each session inside it: a session from 22:00 to 01:15 is two hours on one day and 1:15 on the next.",
	}},
	{Title: "Several timers at once", Source: "tmr config exclusive", Body: []string{
		"Tasks can run side by side, and each counts the full time. So a day's total can exceed the hours you were there. If you would rather do one thing at a time, tmr config exclusive true makes starting a task pause the others; s does it once.",
	}},
	{Title: "Targets", Source: "tmr target, tmr config threshold", Body: []string{
		"A target is the hours a task should get. Its own wins; otherwise the threshold setting applies to every task. Missing is the target minus the total. ⚑ marks a total that has reached it.",
	}},
	{Title: "Will it fit before the deadline?", Source: "tmr due", Body: []string{
		"tmr works the unfinished tasks in the order they are due, starting now, each for the time it is missing. A task fits if its turn ends before its deadline. So a task can be late because of the ones due first, and the forecast says when that is why.",
		"Left is the working time until the deadline: all of it, or only the hours of each day in the workHours setting, weekends included. With 09:00-18:00, a deadline tomorrow at 10:00 seen from 17:00 leaves two hours.",
		"An overdue task is flagged but does not push back the others, as nobody knows when it will be done.",
	}},
	{Title: "One at a time, or several", Source: "tmr config parallel", Body: []string{
		"The forecast must assume how many tasks you work on at once. On auto it takes the timers running now, at least one. With two, the tasks are dealt to two lanes, each to the one free first. Set parallel to a number if auto guesses wrong.",
	}},
	{Title: "Money and rounding", Source: "tmr report --rate 80 --round 15m", Body: []string{
		"An amount is hours times the rate. Rounding goes up, per task and for the whole period, not per session: three calls of five minutes at 15m are one quarter of an hour, not three.",
	}},
	{Title: "Undo", Source: "~/.config/tmr/history", Body: []string{
		"Before each change tmr keeps a copy of the whole file, the last 100 of them. u puts the latest back, whoever made the change: this app or a command in another terminal. A new change drops what was left to redo.",
	}},
	{Title: "Two terminals, one file", Source: "~/.config/tmr/db.json.lock", Body: []string{
		"A change holds a lock while it reads, changes and writes the file, so two commands at the same moment both count. The file is replaced in one step, so a crash leaves the old one or the new one, never half. This app looks for changes every second.",
	}},
}
