package cli

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

func (c *Ctx) sheet() (*track.Sheet, error) {
	by := c.S("by")
	if by != "" && by != "task" && by != "tag" {
		return nil, fail.New("Unknown --by %q. Use: task, tag", by)
	}
	f, err := c.Filter(firstArg(c))
	if err != nil {
		return nil, err
	}
	return track.MakeSheet(c.DB, c.Now, f, by == "tag")
}

func cmdSheet(c *Ctx) error {
	if c.S("format") != "" || c.B("json") {
		if c.B("watch") {
			return fail.New("Use --watch or --format, not both")
		}
		format := strings.ToLower(c.S("format"))
		if c.B("json") {
			format = "json"
		}
		s, err := c.sheet()
		if err != nil {
			return err
		}
		text, err := sheetText(c, s, format)
		if err != nil {
			return err
		}
		if file := c.S("output"); file != "" {
			if err := os.WriteFile(file, []byte(text+"\n"), 0o644); err != nil {
				return fail.New("Could not write %s: %v", file, err)
			}
			c.Print(out.Good("✔") + " Wrote the timesheet to " + file)
			return nil
		}
		_, err = fmt.Fprintln(c.Stdout, text)
		return err
	}
	if c.S("output") != "" {
		return fail.New("--output needs --format (json, csv or md)")
	}
	if c.B("watch") {
		f, err := c.Filter(firstArg(c))
		if err != nil {
			return err
		}
		return openUI(c, uiTarget{tab: "sheet", filter: f, byTag: c.S("by") == "tag"})
	}
	s, err := c.sheet()
	if err != nil {
		return err
	}
	text, err := renderSheet(c, s)
	if err == nil {
		c.Print(text)
	}
	return err
}

func renderSheet(c *Ctx, s *track.Sheet) (string, error) {
	cfg := c.Cfg()
	rate, _, err := track.Billing(c.S("rate"), "", cfg)
	if err != nil {
		return "", err
	}
	label := s.Range.Label
	if len(s.Rows) == 0 {
		match := ""
		if p := firstArg(c); p != "" {
			match = fmt.Sprintf(" matching %q", p)
		}
		return out.Muted("No time tracked " + label + match + "."), nil
	}
	head := "Task"
	if s.ByTag {
		head = "Tag"
	}
	tbl := out.Table{Title: "Timesheet", Info: out.Muted(label), Columns: []out.Column{{Header: head, Max: 32, Flex: true}}}
	for i, b := range s.Buckets {
		drop := 5.0 // empty days go first
		if s.Totals[i] != 0 {
			drop = 1 + float64(len(s.Buckets)-i)/100 // then the oldest days
		}
		tbl.Columns = append(tbl.Columns, out.Column{Header: b.Label, Align: out.Right, Drop: drop,
			Compact: &out.Compact{Header: b.Short, Cell: func(v string) string { return v }}})
	}
	tbl.Columns = append(tbl.Columns, out.Column{Header: "Total", Align: out.Right})
	if rate > 0 {
		tbl.Columns = append(tbl.Columns, out.Column{Header: "Amount", Align: out.Right, Drop: 1})
	}
	dot := out.Muted("·")
	for _, r := range s.Rows {
		name := r.Label + " " + out.Muted(refOf(r.Task))
		if s.ByTag {
			name = out.Tag(r.Label)
			if r.Tag == "" {
				name = out.Muted(r.Label)
			}
		}
		row := []string{name}
		for _, d := range r.Cells {
			if d != 0 {
				row = append(row, when.HM(d))
			} else {
				row = append(row, dot)
			}
		}
		row = append(row, out.Bold(when.HM(r.Total)))
		if rate > 0 {
			row = append(row, track.Money(track.Amount(r.Total, rate), cfg))
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	totalRow := []string{out.Bold("Total")}
	for _, d := range s.Totals {
		if d != 0 {
			totalRow = append(totalRow, out.Bold(when.HM(d)))
		} else {
			totalRow = append(totalRow, dot)
		}
	}
	totalRow = append(totalRow, out.Bold(when.HM(s.Total)))
	if rate > 0 {
		totalRow = append(totalRow, out.Bold(track.Money(track.Amount(s.Total, rate), cfg)))
	}
	tbl.Rows = append(tbl.Rows, nil, totalRow)
	var notes []string
	if s.Unit == "week" {
		notes = append(notes, out.Muted("one column per week"))
	}
	if s.ByTag && slices.ContainsFunc(s.Tasks, func(t *model.Task) bool { return len(t.Tags) > 1 }) {
		notes = append(notes, out.Muted("a task with several tags counts in each; totals count it once"))
	}
	if rate > 0 {
		notes = append(notes, out.Muted(track.Money(rate, cfg)+"/h"))
	}
	if len(notes) > 0 {
		tbl.Footer = [][2]string{notesLine(notes)}
	}
	return tbl.Render(c.Term()), nil
}

func refOf(t *model.Task) string {
	if t == nil {
		return ""
	}
	return t.Ref()
}

type sheetTotals struct {
	Seconds      []int64 `json:"seconds"`
	TotalSeconds int64   `json:"totalSeconds"`
}

type sheetTaskRow struct {
	ID           string   `json:"id"`
	Key          string   `json:"key"`
	Tags         []string `json:"tags"`
	Seconds      []int64  `json:"seconds"`
	TotalSeconds int64    `json:"totalSeconds"`
}

type sheetTagRow struct {
	Tag          *string `json:"tag"` // null: the tasks without a tag
	Seconds      []int64 `json:"seconds"`
	TotalSeconds int64   `json:"totalSeconds"`
}

type sheetJSON struct {
	From    *string     `json:"from"`
	To      *string     `json:"to"`
	Unit    string      `json:"unit"`
	Columns []string    `json:"columns"`
	Rows    any         `json:"rows"`
	Totals  sheetTotals `json:"totals"`
}

func seconds(ds []time.Duration) []int64 {
	out := []int64{}
	for _, d := range ds {
		out = append(out, secs(d))
	}
	return out
}

func sheetText(c *Ctx, s *track.Sheet, format string) (string, error) {
	iso := func(b track.Bucket) string { return when.Date(b.Day, when.ISO, true) }
	hours := func(d int64) string { return fmt.Sprintf("%.2f", float64(d)/3600) }
	switch format {
	case "json":
		v := sheetJSON{Unit: s.Unit, Columns: []string{}, Totals: sheetTotals{Seconds: seconds(s.Totals), TotalSeconds: secs(s.Total)}}
		if n := len(s.Buckets); n > 0 {
			v.From, v.To = optISO(s.Buckets[0].Start), optISO(s.Buckets[n-1].End)
		}
		for _, b := range s.Buckets {
			v.Columns = append(v.Columns, iso(b))
		}
		if s.ByTag {
			rows := []sheetTagRow{}
			for _, r := range s.Rows {
				row := sheetTagRow{Seconds: seconds(r.Cells), TotalSeconds: secs(r.Total)}
				if r.Tag != "" {
					tag := r.Tag
					row.Tag = &tag
				}
				rows = append(rows, row)
			}
			v.Rows = rows
		} else {
			rows := []sheetTaskRow{}
			for _, r := range s.Rows {
				rows = append(rows, sheetTaskRow{ID: r.Task.Ref(), Key: r.Task.Key, Tags: tags(r.Task), Seconds: seconds(r.Cells), TotalSeconds: secs(r.Total)})
			}
			v.Rows = rows
		}
		return strings.TrimRight(string(store.Indent(v)), "\n"), nil
	case "csv":
		head := []string{"task", "id", "tags"}
		if s.ByTag {
			head = []string{"tag"}
		}
		for _, b := range s.Buckets {
			head = append(head, iso(b))
		}
		lines := []string{strings.Join(append(head, "total_hours"), ",")}
		for _, r := range s.Rows {
			cells := []string{r.Tag}
			if !s.ByTag {
				cells = []string{r.Task.Key, r.Task.Ref(), track.Tags(r.Task, true)}
			}
			for _, d := range r.Cells {
				cells = append(cells, hours(secs(d)))
			}
			cells = append(cells, hours(secs(r.Total)))
			for i := range cells {
				cells[i] = csvField(cells[i])
			}
			lines = append(lines, strings.Join(cells, ","))
		}
		return strings.Join(lines, "\n"), nil
	case "md", "markdown":
		line := func(cells []string) string { return "| " + strings.Join(cells, " | ") + " |" }
		esc := func(x string) string { return strings.ReplaceAll(x, "|", `\|`) }
		cell := func(d time.Duration) string {
			if d == 0 {
				return "·"
			}
			return when.HM(d)
		}
		head := []string{"Task"}
		if s.ByTag {
			head = []string{"Tag"}
		}
		align := []string{"---"}
		for _, b := range s.Buckets {
			head, align = append(head, b.Label), append(align, "---:")
		}
		lines := []string{line(append(head, "Total")), line(append(align, "---:"))}
		for _, r := range s.Rows {
			cells := []string{esc(r.Label)}
			for _, d := range r.Cells {
				cells = append(cells, cell(d))
			}
			lines = append(lines, line(append(cells, "**"+when.HM(r.Total)+"**")))
		}
		totals := []string{"**Total**"}
		for _, d := range s.Totals {
			totals = append(totals, "**"+cell(d)+"**")
		}
		lines = append(lines, line(append(totals, "**"+when.HM(s.Total)+"**")), "", "_"+s.Range.Label+"_")
		return strings.Join(lines, "\n"), nil
	}
	return "", fail.New("Unknown format %q. Use: json, csv, md", format)
}
