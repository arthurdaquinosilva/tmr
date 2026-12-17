package ui

import "github.com/arthurdaquinosilva/tuikit/chrome"

// helpGroups are the keys, as the help screen lists them. TestHelp checks
// that every key the app handles is here.
var helpGroups = []chrome.Group{
	{Title: "Timers", Items: []chrome.Binding{
		{Keys: "space", Desc: "start, resume or pause the task"},
		{Keys: "s", Desc: "switch: pause the others, start this one"},
		{Keys: "p", Desc: "pause it at a time gone by (forgot to?)"},
		{Keys: "P", Desc: "pause everything, or resume it all"},
		{Keys: "f", Desc: "finish the task"},
		{Keys: "c", Desc: "throw away the running session"},
	}},
	{Title: "Tasks", Items: []chrome.Binding{
		{Keys: "n", Desc: "new task, started at once (+word is a tag)"},
		{Keys: "e", Desc: "edit the description"},
		{Keys: "R", Desc: "rename"},
		{Keys: "#", Desc: "set the tags"},
		{Keys: "+ -", Desc: "add or subtract time, with a note"},
		{Keys: "d", Desc: "deadline (empty removes it)"},
		{Keys: "t", Desc: "target: the hours it should get"},
		{Keys: "D", Desc: "delete the task, or in its details the entry"},
		{Keys: "u ctrl+r", Desc: "undo · redo any change, from here or a shell"},
	}},
	{Title: "Details (enter)", Items: []chrome.Binding{
		{Keys: "< >", Desc: "move the start · the end of a session"},
		{Keys: "esc", Desc: "back to the list"},
	}},
	{Title: "Views", Items: []chrome.Binding{
		{Keys: "1-5 tab", Desc: "switch view"},
		{Keys: "↑↓ j k g G", Desc: "select · first, last"},
		{Keys: "/", Desc: "filter by name, or by +tag; esc clears it"},
		{Keys: "a", Desc: "Now: idle and finished tasks too"},
		{Keys: "r o", Desc: "Report: period · order"},
		{Keys: "b", Desc: "Report, Timesheet: by task or by tag"},
		{Keys: "[ ] 0", Desc: "Timesheet: earlier, later · today"},
		{Keys: "v", Desc: "Timesheet: week or month"},
	}},
	{Title: "General", Items: []chrome.Binding{
		{Keys: "T", Desc: "next colour theme"},
		{Keys: "? q", Desc: "this help · quit (timers keep running)"},
	}},
}
