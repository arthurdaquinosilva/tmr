// Command tmr is a time tracker for the terminal: commands that start, pause
// and report on tasks, and a full-screen app, tmr ui.
package main

import (
	_ "github.com/arthurdaquinosilva/tuikit/termsetup" // first: see its doc

	"os"

	"github.com/arthurdaquinosilva/tmr/internal/cli"
)

var version = "dev"

func main() { os.Exit(cli.Run(os.Args[1:], cli.System(version))) }
