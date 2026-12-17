package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
)

// Shells are the shells tmr completion supports.
var Shells = []string{"zsh", "bash", "fish"}

// cmdCompletion prints a completion script. The scripts ask tmr itself what
// to offer (tmr _complete), so they never need updating.
func cmdCompletion(c *Ctx) error {
	shell := firstArg(c)
	if shell == "" {
		if shell = filepath.Base(os.Getenv("SHELL")); shell == "." {
			shell = "zsh"
		}
	}
	script, ok := map[string]string{"zsh": zshCompletion, "bash": bashCompletion, "fish": fishCompletion}[shell]
	if !ok {
		return fail.New("Unsupported shell %q. Use %s", shell, strings.Join(Shells, ", "))
	}
	_, err := io.WriteString(c.Stdout, script)
	return err
}

const zshCompletion = `#compdef tmr
# Add to ~/.zshrc (after compinit):  source <(tmr completion zsh)
_tmr() {
  local -a found
  if (( CURRENT == 2 )); then
    found=(${(f)"$(tmr _complete commands 2>/dev/null)"})
    _describe 'command' found
  elif [[ ${words[CURRENT]} == -* ]]; then
    found=(${(f)"$(tmr _complete options ${words[2]} 2>/dev/null)"})
    _describe 'option' found
  else
    found=(${(f)"$(tmr _complete args ${words[2]} 2>/dev/null)"})
    compadd -- "${found[@]}"
  fi
}
if [[ $funcstack[1] == _tmr ]]; then _tmr "$@"; else compdef _tmr tmr; fi
`

const bashCompletion = `# Add to ~/.bashrc:  eval "$(tmr completion bash)"
_tmr() {
  local cur=${COMP_WORDS[COMP_CWORD]} what=args k
  cur=${cur//\\/}
  COMPREPLY=()
  if [ "$COMP_CWORD" -eq 1 ]; then
    what=names
  elif [[ $cur == -* ]]; then
    what=flags
  fi
  while IFS= read -r k; do
    [[ -n $k && $k == "$cur"* ]] && COMPREPLY+=("$(printf '%q' "$k")")
  done < <(tmr _complete "$what" "${COMP_WORDS[1]}" 2>/dev/null)
}
complete -F _tmr tmr
`

const fishCompletion = `# Save as ~/.config/fish/completions/tmr.fish:  tmr completion fish > ~/.config/fish/completions/tmr.fish
function __tmr_complete
    set -l words (commandline -opc)
    if test (count $words) -eq 1
        tmr _complete commands 2>/dev/null | string replace -r '(?<!\\\\):' \t | string replace -a '\\:' ':'
    else if string match -q -- '-*' (commandline -ct)
        tmr _complete options $words[2] 2>/dev/null | string replace -r '(?<!\\\\):' \t | string replace -a '\\:' ':'
    else
        tmr _complete args $words[2] 2>/dev/null
    end
end
complete -c tmr -f -a '(__tmr_complete)'
`

// cmdComplete answers the completion scripts: commands and options with a
// description after a colon (as zsh's _describe wants), the rest bare.
func cmdComplete(c *Ctx) error {
	var lines []string
	arg := ""
	if len(c.Args) > 1 {
		arg = c.Args[1]
	}
	described := func(word, desc string) string { return word + ":" + strings.ReplaceAll(desc, ":", `\:`) }
	switch firstArg(c) {
	case "commands":
		for _, cmd := range Commands {
			if !cmd.Hidden {
				lines = append(lines, described(cmd.Name, cmd.Summary))
			}
		}
	case "names":
		for _, cmd := range Commands {
			if !cmd.Hidden {
				lines = append(append(lines, cmd.Name), cmd.Aliases...)
			}
		}
	case "options", "flags":
		cmd := Find(arg)
		if cmd == nil {
			return nil
		}
		for _, o := range cmd.Opts {
			if c.Args[0] == "flags" {
				lines = append(lines, "--"+o.Name)
			} else {
				lines = append(lines, described("--"+o.Name, o.Desc))
			}
		}
	case "args":
		lines = completeArgs(c, arg)
	case "tasks":
		lines = taskNames(c)
	}
	for _, l := range lines {
		fmt.Fprintln(c.Stdout, l)
	}
	return nil
}

// completeArgs is what the arguments of a command can be.
func completeArgs(c *Ctx, name string) []string {
	if name == "help" {
		var names []string
		for _, cmd := range Commands {
			if !cmd.Hidden {
				names = append(names, cmd.Name)
			}
		}
		return names
	}
	cmd := Find(name)
	if cmd == nil {
		return nil
	}
	switch cmd.Name {
	case "config":
		return model.ConfigKeys
	case "completion":
		return Shells
	case "status", "ui", "undo", "redo", "history", "doctor", "import":
		return nil
	}
	return taskNames(c)
}

// taskNames are the tasks' names, the most recently active first.
func taskNames(c *Ctx) []string {
	tasks := slices.Clone(c.DB.Tasks)
	slices.SortStableFunc(tasks, func(a, b *model.Task) int { return b.LastActivity(c.Now).Compare(a.LastActivity(c.Now)) })
	var names []string
	for _, t := range tasks {
		names = append(names, t.Key)
	}
	return names
}
