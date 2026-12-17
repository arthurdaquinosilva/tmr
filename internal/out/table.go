package out

import (
	"cmp"
	"slices"
	"strings"

	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/widget"
)

// Align is how a column's cells sit in it.
type Align int

// Alignments.
const (
	Left Align = iota
	Right
	Center
)

// Column is one column of a printed Table.
type Column struct {
	Header string
	Align  Align
	Max    int  // the widest it gets; longer cells wrap inside it
	Flex   bool // the name-like column that gives up width in a summary
	// Drop ranks the column for the summary under records: 0 is always
	// there; higher values are added later, so drop first when space is short.
	Drop float64
	// Compact is a narrower form (Status as its icon), tried before giving up
	// on the table, and used in the summary.
	Compact *Compact
}

// Compact is a column's narrower form.
type Compact struct {
	Header string
	Cell   func(string) string
}

// Table is rows under column titles, printed in a card that fits the
// terminal: when the columns don't fit, each row becomes a record, a block of
// "Field  value" lines (like MySQL's vertical output), and a summary with the
// columns that matter most follows them. Nothing is ever hidden or cut.
type Table struct {
	Title, Info string
	Above       []string // lines above the column titles, wrapped to the width
	Columns     []Column
	Rows        [][]string // a nil row leaves a blank line between groups
	// Under holds, for each row, pieces of detail set below it from the
	// UnderAt column on, as many to a line as fit. May be nil.
	Under   [][]string
	UnderAt int
	Footer  [][2]string
}

// Fits reports whether the table can print as rows in term cells, its columns
// compact if need be, rather than as records.
func (t Table) Fits(term int) bool {
	return term <= 0 || sum(t.widths(true))+cardChrome() <= term
}

// under is row i's details, flowed into lines of at most w cells.
func (t Table) under(i, w int) []string {
	if i >= len(t.Under) || len(t.Under[i]) == 0 {
		return nil
	}
	return Flow(t.Under[i], 0, w)
}

// gap is the whitespace between columns, as in tmr ui.
const gap = widget.TableGap

// cardChrome is the columns a card adds around its content.
func cardChrome() int { return 2 + 2*widget.CardPadX }

// Card prints lines in a card as wide as they need, up to term cells (0: no
// limit); longer lines wrap.
func Card(title, info string, lines []string, term int) string {
	inner := Width(title) + 4
	if info != "" {
		inner += Width(info) + 2
	}
	for _, l := range lines {
		inner = max(inner, Width(l))
	}
	if term > 0 {
		inner = min(inner, term-cardChrome())
	}
	inner = max(inner, 8)
	var body []string
	for _, l := range lines {
		body = append(body, Wrap(l, inner)...)
	}
	return box(title, info, body, inner)
}

func box(title, info string, body []string, inner int) string {
	w := inner + cardChrome()
	if title != "" && Width(title)+6 > w { // the title must fit in the top edge
		title = Clip(title, max(1, w-6))
	}
	return widget.Card(title, info, body, w, len(body)+widget.CardChrome, false)
}

func (t Table) cell(c Column, compact bool, r []string, i int) string {
	v := ""
	if i < len(r) {
		v = r[i]
	}
	if compact && c.Compact != nil {
		return c.Compact.Cell(v)
	}
	return v
}

func head(c Column, compact bool) string {
	if compact && c.Compact != nil {
		return c.Compact.Header
	}
	return c.Header
}

// widths are the columns' natural widths, capped at their Max.
func (t Table) widths(compact bool) []int {
	w := make([]int, len(t.Columns))
	for i, c := range t.Columns {
		w[i] = Width(head(c, compact))
		for _, r := range t.Rows {
			if r != nil {
				w[i] = max(w[i], Width(t.cell(c, compact, r, i)))
			}
		}
		if c.Max > 0 {
			w[i] = min(w[i], c.Max)
		}
	}
	return w
}

func sum(ws []int) int {
	n := 0
	for i, w := range ws {
		if i > 0 {
			n += gap
		}
		n += w
	}
	return n
}

// footerWidth is the room the footer lines want.
func (t Table) footerWidth() int {
	n := 0
	for _, f := range t.Footer {
		w := Width(f[0])
		if f[1] != "" {
			w += 3 + Width(f[1])
		}
		n = max(n, w)
	}
	return n
}

// Render prints the table for a terminal term cells wide (0: no limit).
func (t Table) Render(term int) string {
	compact := false
	w := t.widths(false)
	if term > 0 && sum(w)+cardChrome() > term {
		compact = true // a column's narrow form may be enough
		w = t.widths(true)
	}
	if term > 0 && sum(w)+cardChrome() > term {
		return t.records(term)
	}
	inner := sum(w)
	if f := t.footerWidth(); f > inner {
		inner = f
		if term > 0 {
			inner = min(inner, term-cardChrome())
		}
	}
	inner = max(inner, Width(t.Title)+4)
	for _, l := range t.Above {
		if w := Width(l); w > inner {
			inner = w
			if term > 0 {
				inner = min(inner, term-cardChrome())
			}
		}
	}
	lead := 0
	for _, cw := range w[:t.UnderAt] {
		lead += cw + gap
	}
	for i := range t.Under { // details widen the card, up to the terminal
		want := lead + Width(strings.Join(t.under(i, 0), ""))
		if term > 0 {
			want = min(want, term-cardChrome())
		}
		inner = max(inner, want)
	}
	// Columns take what the footer added, in their flex column (or the last).
	if extra := inner - sum(w); extra > 0 && len(w) > 0 {
		at := slices.IndexFunc(t.Columns, func(c Column) bool { return c.Flex })
		if at < 0 {
			at = len(w) - 1
		}
		w[at] += extra
	}

	body := t.above(inner)
	body = append(body, t.line(w, func(i int) string { return Muted(head(t.Columns[i], compact)) }, false))
	indent := 0
	for _, cw := range w[:t.UnderAt] {
		indent += cw + gap
	}
	for i, r := range t.Rows {
		if r == nil {
			body = append(body, "")
			continue
		}
		body = append(body, t.row(w, r, compact)...)
		for _, l := range t.under(i, inner-indent) {
			body = append(body, strings.Repeat(" ", indent)+l)
		}
	}
	body = append(body, t.footer(inner)...)
	return box(t.Title, t.Info, body, inner)
}

// above is the lines over the column titles, wrapped, and a blank line.
func (t Table) above(inner int) []string {
	var lines []string
	for _, l := range t.Above {
		lines = append(lines, Wrap(l, inner)...)
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	return lines
}

// line lays out one line of cells in the column widths, cutting none.
func (t Table) line(w []int, cell func(int) string, cut bool) string {
	var b strings.Builder
	for i, c := range t.Columns {
		if i > 0 {
			b.WriteString(strings.Repeat(" ", gap))
		}
		s := cell(i)
		if cut {
			s = Clip(s, w[i])
		}
		if i == len(t.Columns)-1 && c.Align == Left {
			b.WriteString(s) // no trailing spaces
			continue
		}
		b.WriteString(Pad(s, w[i], c.Align))
	}
	return strings.TrimRight(b.String(), " ")
}

// row is a row's lines: as many as its tallest cell, wrapped to its column.
func (t Table) row(w []int, r []string, compact bool) []string {
	parts := make([][]string, len(t.Columns))
	height := 1
	for i, c := range t.Columns {
		v := t.cell(c, compact, r, i)
		if Width(v) <= w[i] {
			parts[i] = []string{v}
		} else {
			for _, l := range Wrap(v, w[i]) {
				parts[i] = append(parts[i], Clip(l, w[i]))
			}
		}
		height = max(height, len(parts[i]))
	}
	lines := make([]string, height)
	for k := range lines {
		lines[k] = t.line(w, func(i int) string {
			if k < len(parts[i]) {
				return parts[i][k]
			}
			return ""
		}, false)
	}
	return lines
}

// footer is a blank line, then each [left, right] spread across the width,
// or wrapped when they don't fit side by side.
func (t Table) footer(inner int) []string {
	if len(t.Footer) == 0 {
		return nil
	}
	lines := []string{""}
	for _, f := range t.Footer {
		l, r := f[0], f[1]
		if Width(l)+Width(r)+3 <= inner || (l == "" && Width(r) <= inner) {
			lines = append(lines, strings.TrimRight(layout.Spread(l, r, inner), " "))
			continue
		}
		for _, part := range Wrap(l, inner) {
			lines = append(lines, Clip(part, inner))
		}
		if r != "" {
			lines = append(lines, Pad(Clip(r, inner), inner, Right))
		}
	}
	return lines
}

// summaryCol is a column chosen for the summary, and its width.
type summaryCol struct {
	i int
	w int
}

// summary picks the columns of the summary under the records: those that
// never drop (in their compact form), then the others, lowest Drop first,
// while they fit. Nil when it can't fit or there is only one row.
func (t Table) summary(room int) []summaryCol {
	n := 0
	for _, r := range t.Rows {
		if r != nil {
			n++
		}
	}
	if n < 2 {
		return nil
	}
	natural := t.widths(true)
	total := func(cols []summaryCol) int {
		ws := make([]int, len(cols))
		for k, c := range cols {
			ws[k] = c.w
		}
		return sum(ws)
	}
	var cols []summaryCol
	for i, c := range t.Columns {
		if c.Drop == 0 {
			cols = append(cols, summaryCol{i, natural[i]})
		}
	}
	if len(cols) == 0 {
		return nil
	}
	for k := range cols { // too wide even so: the flex column is cut, down to 6
		if over := total(cols) - room; over > 0 && t.Columns[cols[k].i].Flex {
			cols[k].w = max(6, cols[k].w-over)
		}
	}
	if total(cols) > room {
		return nil
	}
	var rest []int
	for i, c := range t.Columns {
		if c.Drop > 0 {
			rest = append(rest, i)
		}
	}
	slices.SortStableFunc(rest, func(a, b int) int { return cmp.Compare(t.Columns[a].Drop, t.Columns[b].Drop) })
	for _, i := range rest {
		more := append(slices.Clone(cols), summaryCol{i, natural[i]})
		slices.SortFunc(more, func(a, b summaryCol) int { return a.i - b.i })
		if total(more) <= room {
			cols = more
		}
	}
	return cols
}

// records prints each row as a block of "Field  value" lines, a blank line
// between rows, then the summary and the footer.
func (t Table) records(term int) string {
	room := term - cardChrome()
	labelW := 0
	for _, c := range t.Columns {
		labelW = max(labelW, Width(c.Header))
	}
	longest := 0
	for _, r := range t.Rows {
		for i, c := range t.Columns {
			if r != nil {
				longest = max(longest, Width(t.cell(c, false, r, i)))
			}
		}
	}
	valueW := max(8, min(room-labelW-gap, max(longest, t.footerWidth()-labelW-gap)))
	inner := labelW + gap + valueW
	cols := t.summary(room)
	if cols != nil {
		ws := make([]int, len(cols))
		for k, c := range cols {
			ws[k] = c.w
		}
		inner = max(inner, sum(ws))
	}
	body := t.above(inner)
	first := true
	for ri, r := range t.Rows {
		if r == nil {
			continue
		}
		if !first {
			body = append(body, "")
		}
		first = false
		for i, c := range t.Columns {
			v := t.cell(c, false, r, i)
			for k, part := range Wrap(v, valueW) {
				label := ""
				if k == 0 {
					label = Muted(c.Header)
				}
				body = append(body, strings.TrimRight(Pad(label, labelW, Right)+strings.Repeat(" ", gap)+Clip(part, valueW), " "))
			}
		}
		for _, l := range t.under(ri, valueW) {
			body = append(body, strings.Repeat(" ", labelW+gap)+l)
		}
	}
	if cols != nil {
		ws := make([]int, len(t.Columns))
		sub := Table{Columns: make([]Column, len(cols))}
		for k, c := range cols {
			sub.Columns[k] = t.Columns[c.i]
			ws[k] = c.w
		}
		ws = ws[:len(cols)]
		body = append(body, "", sub.line(ws, func(k int) string { return Muted(head(sub.Columns[k], true)) }, true))
		for _, r := range t.Rows {
			if r == nil {
				body = append(body, "")
				continue
			}
			body = append(body, sub.line(ws, func(k int) string { return t.cell(t.Columns[cols[k].i], true, r, cols[k].i) }, true))
		}
	}
	body = append(body, t.footer(inner)...)
	return box(t.Title, t.Info, body, inner)
}
