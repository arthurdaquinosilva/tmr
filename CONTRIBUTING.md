# Contributing to tmr

Thanks for helping. tmr is small on purpose: a few files, no runtime dependencies, Node ≥ 22.

## Setup

```sh
git clone git@github.com:arthurdaquinosilva/tmr.git && cd tmr
npm install          # dev tools only: ESLint and TypeScript
npm link             # makes `tmr` run your working copy
```

Use a scratch data folder so you never touch your real timers:

```sh
TMR_HOME=/tmp/tmr-dev tmr start test
```

## Before you open a pull request

```sh
npm run verify       # lint + type check + tests: the same as CI
```

- **Add a test** for every fix and feature. Most tests drive the real CLI (`test/cli.test.js`); pure date and time logic is in `test/time.test.js` and `test/dst.test.js`.
- **Tests must not depend on the clock.** Use fixed past dates (`--at "2026-11-03 09:00"`, `--since 2026-11-02`) instead of "today" or "tomorrow", which change with the time of day.
- **Update `CHANGELOG.md`** under a new version heading, and the README if the behaviour people see changes.

## Where things are

| Path | What |
| --- | --- |
| `src/cli.js` | Command table (names, options, help) and the entry point |
| `src/commands/` | One file per area: tracking, status, reports, sheet, planning, editing, setup; `shared.js` has lookup, filters and forecasts |
| `src/tasks.js` | The task model. Status is derived from the data, never stored |
| `src/store.js` | Reading, validating and atomically writing `db.json`; the lock; undo history |
| `src/time.js` | Parsing and formatting durations, dates and deadlines |
| `src/ui.js` | Colors, width-aware text, and the box table that fits the terminal |

## Rules of thumb

- **Never lose data.** Writes go through `save()` (atomic, locked, undoable). A change to the file format bumps `SCHEMA_VERSION` and gets a fixture: see `test/fixtures/README.md`.
- **Machine-readable output is an API.** Don't rename or reorder JSON fields or CSV columns; add new ones at the end.
- **No runtime dependencies.** Node's standard library covers what tmr needs.
- **Errors say what to do next**, ideally with the exact command.

## Releasing (maintainers)

Bump `version` in `package.json`, update the install commands in the README, add the dated `CHANGELOG.md` entry, commit, then `git tag -a vX.Y.Z -m "tmr X.Y.Z" && git push origin main vX.Y.Z`. The release workflow checks the tag matches, runs the tests and publishes the release with notes from the changelog.
