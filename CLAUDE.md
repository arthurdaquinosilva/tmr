# tmr

A time tracker for the terminal, sibling of pulse (../pulse), grove (../grove) and harbor (../harbor), built on tuikit
(../tuikit). It must look and behave like them: follow tuikit's DESIGN.md, and put shared UI changes in tuikit, not here.

CONTRIBUTING.md has the layout and the rules. What is easy to get wrong:

- **Compatibility.** tmr 1.x was written in Node (up to tag v1.24.0). 2.0 reads and writes the same `db.json` (schema
  v3), history and lock, and prints the same JSON, CSV and Markdown. Keep it so.
- **Never test on the real data** in `~/.config/tmr`: set `TMR_HOME`, or copy the folder.
- **Times from the store are local** (`store.ParseTime`): days are split and dates shown in the time's own zone.
- **The app changes nothing itself.** `internal/ui` builds a command line and `cli.Doer` runs it, so a new key needs a
  command first. `ui` cannot import `cli`; its tests can, from package `ui_test`.
- `Model.sync` works out the rows after every message; drawing, keys and clicks all use them. Put new derived state there.
- `internal/out/style.go` says what each colour means; keep it true in printed output and in the app.
- `ui.DemoDB` is behind `--demo`, the tests and docs/*.svg; keep it realistic.
- A release: date CHANGELOG.md and `docs/tmr.1` (its first line), tag, `make dist` from the tag, a GitHub release with
  dist/*, then `make formula` and push the result to github.com/arthurdaquinosilva/homebrew-tap as Formula/tmr.rb.
