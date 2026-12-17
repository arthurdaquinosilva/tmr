package out

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func plain(t *testing.T) {
	t.Helper()
	if err := Setup(Options{Color: "never"}); err != nil {
		t.Fatal(err)
	}
}

func sample() Table {
	status := &Compact{Cell: func(v string) string { return strings.SplitN(v, " ", 2)[0] }}
	return Table{
		Title: "Report", Info: "today",
		Columns: []Column{
			{Header: "ID", Align: Right},
			{Header: "Status", Compact: status},
			{Header: "Task", Max: 32, Flex: true},
			{Header: "Description", Max: 40, Drop: 7},
			{Header: "Duration", Align: Right},
		},
		Rows: [][]string{
			{"t1", "● running", "Database Task", "index tuning", "00h 36m 08s"},
			{"t3", "‖ paused", "C Compiler Task", "—", "00h 02m 36s"},
			nil,
			{"t4", "✔ finished", "Redis Task", "caching layer", "00h 02m 18s"},
		},
		Footer: [][2]string{{"3 tasks · ● 1 running", "Total 00h 41m 02s"}},
	}
}

func TestTableFitsAndKeepsEverything(t *testing.T) {
	plain(t)
	for _, term := range []int{0, 120, 80, 60, 50, 40, 30} {
		got := sample().Render(term)
		lines := strings.Split(got, "\n")
		for _, l := range lines {
			if term > 0 && ansi.StringWidth(l) > term {
				t.Errorf("term %d: line too wide (%d): %q", term, ansi.StringWidth(l), l)
			}
		}
		for _, want := range []string{"t1", "Database", "Total 00h 41m 02s"} {
			if !strings.Contains(got, want) {
				t.Errorf("term %d: lost %q:\n%s", term, want, got)
			}
		}
		if term == 0 || term >= 80 {
			if !strings.Contains(got, "● running   Database Task") {
				t.Errorf("term %d: not a table:\n%s", term, got)
			}
		}
		if term == 50 && !strings.Contains(got, "Description  index tuning") {
			t.Errorf("term 50: records expected:\n%s", got)
		}
	}
}

func TestWrapKeepsSymbolsWithTheirWord(t *testing.T) {
	plain(t)
	got := Wrap("9h 00m missing · 20h 00m left · ✔ fits", 22)
	for _, l := range got {
		if strings.HasSuffix(l, "✔") || strings.HasSuffix(l, "·") || strings.HasSuffix(l, " 20h") {
			t.Errorf("bad break: %q", got)
		}
		if ansi.StringWidth(l) > 22 {
			t.Errorf("too wide: %q", l)
		}
	}
	if got := Wrap("a-very-long-word-without-spaces", 10); len(got) != 4 {
		t.Errorf("long words split: %q", got)
	}
}
