// Package fail is the error a person can fix: an unknown task, a bad time, a
// data file another tmr holds. tmr prints its message and exits with status 1;
// any other error is a bug, and exits with status 2.
package fail

import "fmt"

// Error is a mistake or a situation the user can act on. Its message says
// what to do next, ideally with the exact command.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// New makes an Error from a format and its arguments.
func New(format string, args ...any) error {
	return &Error{Msg: fmt.Sprintf(format, args...)}
}
