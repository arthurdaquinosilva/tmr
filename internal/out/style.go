// Package out draws what tmr prints: one-line messages and tables set in
// cards, in tuikit's look, so a report in the scrollback looks like the same
// report in tmr ui.
//
// What each colour means in tmr. Keep this true: a hue that means one thing
// here must not mean another anywhere, in printed output or in tmr ui.
//
//   - Green: running, time being tracked now; and a step done (✔).
//   - Yellow: paused; and warnings, such as a timer left running (⚠).
//   - Blue: finished.
//   - Muted: idle, and anything absent (—).
//   - Red: a target reached (⚑), a deadline at risk or missed, a deletion, an error.
//   - Orange: a task finished after its deadline.
//   - Teal: tags.
//   - Accent: commands to type and keys to press.
package out

import (
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/layout"
	"github.com/arthurdaquinosilva/tuikit/style"
)

// Options say how to colour output.
type Options struct {
	Color string // auto, always or never
	Theme string // a tuikit theme; "" is dark, or mono under NO_COLOR
	Cards string // bordered or filled
	TTY   bool   // stdout is a terminal
}

var colour bool

// Setup chooses the theme, card style and colour profile. With auto, output
// is coloured on a terminal, unless NO_COLOR is set (then it is mono: bold
// and faint only) or FORCE_COLOR says otherwise; never draws plain text.
func Setup(o Options) error {
	if err := style.SetCards(o.Cards); err != nil {
		return err
	}
	on := o.TTY
	switch o.Color {
	case "always":
		on = true
	case "never":
		on = false
	default:
		if f, ok := os.LookupEnv("FORCE_COLOR"); ok && os.Getenv("NO_COLOR") == "" {
			on = f != "0" && f != "false"
		}
	}
	theme := o.Theme
	if theme == "" && os.Getenv("NO_COLOR") != "" && o.Color != "always" {
		theme = "mono"
	}
	if err := style.Configure(theme); err != nil {
		return err
	}
	colour = on
	switch {
	case !on:
		lipgloss.SetColorProfile(termenv.Ascii) // plain text: no colour, no bold
	case lipgloss.ColorProfile() == termenv.Ascii:
		lipgloss.SetColorProfile(termenv.TrueColor) // asked for colour where none was detected
	}
	return nil
}

// Colour reports whether output is coloured.
func Colour() bool { return colour }

// Text styles.
func Muted(s string) string { return style.S.Muted.Render(s) }
func Faint(s string) string { return style.S.Faint.Render(s) }
func Bold(s string) string  { return style.S.Bold.Render(s) }
func Title(s string) string { return style.S.Title.Render(s) }

// Key is a command to type or a key to press.
func Key(s string) string { return style.FG(style.C.Accent).Render(s) }

// Hue paints s in a colour of the theme.
func Hue(c lipgloss.Color, s string) string { return style.FG(c).Render(s) }

// Colours by meaning; see the package comment.
func Good(s string) string { return Hue(style.C.Green, s) }
func Warn(s string) string { return Hue(style.C.Yellow, s) }
func Bad(s string) string  { return Hue(style.C.Red, s) }
func Late(s string) string { return Hue(style.C.Orange, s) }
func Done(s string) string { return Hue(style.C.Blue, s) }
func Tag(s string) string  { return Hue(style.C.Teal, s) }

// StatusColor is a status's hue.
func StatusColor(st string) lipgloss.Color {
	switch st {
	case model.Running:
		return style.C.Green
	case model.Paused:
		return style.C.Yellow
	case model.Finished:
		return style.C.Blue
	}
	return style.C.Muted
}

var icons = map[string]string{model.Running: "●", model.Paused: "‖", model.Idle: "○", model.Finished: "✔"}

// Icon is a status's symbol, uncoloured: ● ‖ ○ ✔.
func Icon(st string) string { return icons[st] }

// StatusIcon is a status's symbol in its colour.
func StatusIcon(st string) string { return Hue(StatusColor(st), icons[st]) }

// StatusBadge is a status's symbol and name in its colour: "● running".
func StatusBadge(st string) string { return Hue(StatusColor(st), icons[st]+" "+st) }

// BadgeIcon is the icon of a StatusBadge, in its colour: a Status column's
// compact form.
func BadgeIcon(badge string) string {
	plain := ansi.Strip(badge)
	for st, icon := range icons {
		if strings.HasPrefix(plain, icon) {
			return StatusIcon(st)
		}
	}
	return badge
}

// Dash is the mark of something absent.
func Dash() string { return Muted("—") }

// Width is the display width of s, ignoring escape codes.
func Width(s string) int { return layout.Width(s) }

// Pad fits s into w cells, aligned; it never cuts.
func Pad(s string, w int, a Align) string {
	gap := w - Width(s)
	if gap <= 0 {
		return s
	}
	switch a {
	case Right:
		return strings.Repeat(" ", gap) + s
	case Center:
		return strings.Repeat(" ", gap/2) + s + strings.Repeat(" ", gap-gap/2)
	}
	return s + strings.Repeat(" ", gap)
}

// Clip cuts s to max cells, ending in "…"; max 0 leaves it alone.
func Clip(s string, max int) string {
	if max <= 0 || Width(s) <= max {
		return s
	}
	return ansi.Truncate(s, max, "…")
}

// nbsp holds words together while wrapping.
const nbsp = "\u00a0"

// Wrap word-wraps s to max cells, keeping colours across the breaks and
// splitting only words longer than a line. A lone symbol stays with the word
// after it ("✔ fits", "· due"), and a span with its unit ("1d 11h"). max 0
// leaves s on one line.
func Wrap(s string, max int) []string {
	if max <= 0 || Width(s) <= max {
		return []string{s}
	}
	words := strings.Split(s, " ")
	for i := 0; i < len(words)-1; i++ {
		plain := ansi.Strip(words[i])
		if k := strings.LastIndex(plain, nbsp); k >= 0 {
			plain = plain[k+len(nbsp):] // the last word of a glued group
		}
		next := ansi.Strip(words[i+1])
		symbol := len([]rune(plain)) == 1 && !isWordRune([]rune(plain)[0])
		span := isSpanHead(plain) && isSpanTail(next)
		if (symbol || span) && Width(words[i])+1+Width(words[i+1]) <= max {
			words[i] += nbsp + words[i+1]
			words = append(words[:i+1], words[i+2:]...)
			i--
		}
	}
	wrapped := ansi.Wrap(strings.Join(words, " "), max, "")
	lines := strings.Split(strings.ReplaceAll(wrapped, nbsp, " "), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return lines
}

func isWordRune(r rune) bool {
	return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 0x2fff && r < 0xfe00 || (r >= 0xc0 && r < 0x2000)
}

// isSpanHead is "1d" or "12h", the head of "1d 11h" or "12h 05m".
func isSpanHead(s string) bool {
	if len(s) < 2 || (s[len(s)-1] != 'd' && s[len(s)-1] != 'h') {
		return false
	}
	for _, r := range s[:len(s)-1] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isSpanTail(s string) bool {
	return len(s) >= 3 && s[0] >= '0' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9' && (s[2] == 'h' || s[2] == 'm')
}

// Flow lays out pieces on one line with gap spaces between them, moving those
// that do not fit to lines below, indented.
func Flow(pieces []string, indent, max int) []string {
	var parts []string
	for _, p := range pieces {
		if strings.TrimSpace(ansi.Strip(p)) != "" {
			parts = append(parts, p)
		}
	}
	joined := strings.Join(parts, "  ")
	if max <= 0 || Width(joined) <= max {
		return []string{joined}
	}
	lead := strings.Repeat(" ", indent)
	var lines []string
	line := ""
	for _, p := range parts {
		if line != "" && Width(strings.TrimRight(line+"  "+p, " ")) <= max {
			line += "  " + p
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		first := line == "" && len(lines) == 0
		body := p
		if !first {
			body = strings.TrimSpace(p)
		}
		room := max
		if !first {
			room -= indent
		}
		w := Wrap(body, room)
		for i, l := range w[:len(w)-1] {
			if first && i == 0 {
				lines = append(lines, l)
			} else {
				lines = append(lines, lead+l)
			}
		}
		last := w[len(w)-1]
		if first && len(w) == 1 {
			line = last
		} else {
			line = lead + last
		}
	}
	lines = append(lines, line)
	for i := range lines {
		lines[i] = Clip(strings.TrimRight(lines[i], " "), max)
	}
	return lines
}

// Logo is tmr's name two rows tall in half blocks, shaded along the theme's
// gradient, as every tuikit app draws its own.
var Logo = chrome.Logo{Rows: [2][]string{
	{"▀█▀", "█▀▄▀█", "█▀█"},
	{" █ ", "█ ▀ █", "█▀▄"},
}}
