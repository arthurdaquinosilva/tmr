# Contributing to tmr

Thanks for helping. tmr aims to be quick to use, never to lose data, and to explain what it shows.

## Getting started

```sh
make run              # build, and open the app with made-up tasks
make check            # gofmt + vet + tests: run before every commit
TMR_HOME=/tmp/tmr-dev ./bin/tmr start test   # never try things on your real timers
```

Go 1.26 or newer (go.mod asks for the 1.27.5 toolchain, which go fetches). The UI kit,
[tuikit](https://github.com/arthurdaquinosilva/tuikit), is an ordinary public module. To change tmr and tuikit
together, check tuikit out next to tmr and run `go work init . ../tuikit` (go.work is not committed).

## How the code is laid out

- `internal/when`: parses and formats durations, dates, deadlines and working hours. Pure and fuzzed.
- `internal/model`: tasks, sessions and settings, and the deadline forecast. A task's status is worked out, never stored.
- `internal/store`: reads, checks and atomically writes `db.json`; the lock; the undo history. Fuzzed.
- `internal/track`: what commands and the app share: finding tasks, filters, timesheets, and the actions.
- `internal/out`: printed cards and tables that fit any width, and what each colour means.
- `internal/cli`: the command table (`commands.go`), and what each command does. Help, completion and the man page come
  from the table.
- `internal/ui`: `tmr ui`. It only reads the data; to change it, it runs tmr commands.

## Making a change

- **Never lose data.** Writes go through `Store.Save`, under the lock. A change to the file format bumps
  `store.SchemaVersion` and gets a fixture: see `internal/store/testdata/README.md`.
- **Machine-readable output is an API.** Don't rename or reorder JSON fields or CSV columns; add new ones at the end.
- **Errors say what to do next**, ideally with the exact command.
- **Tests run at a fixed time** (`setup` in `internal/cli`, `open` in `internal/ui`), never at the time of day.
- **UI.** Follow tuikit's DESIGN.md. Every view must fill every terminal size in every theme (`frametest`), and mono
  must stay readable. Look at the result with `make frames` and `make screenshots`.
- **Commands and options** go in the table; then run `make man`.

## Before you open a pull request

`make check` and `make lint` pass, the changelog says what changed for users, and the screenshots are regenerated if a
view changed.
