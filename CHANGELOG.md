# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project uses [Semantic Versioning](https://semver.org/).

## [1.1.0] - 2026-12-01

### Added

- `report --watch` (`-W`) and `log <task> --watch` (`-w`): live views whose clocks update every second, like `status -w`. They reload the data on each tick, so changes from other terminals show up.

## [1.0.0] - 2026-11-21

First release.

### Added

- Task statuses (running, paused, idle, finished), shown in every view.
- Tracking: `start`, `switch`, `pause`, `resume`, `finish`, `cancel`. When no task is named, the command picks one: `pause` stops everything running, `resume` picks the last task paused, and `finish` uses the one running task.
- `--at` on every tracking command for times you forgot to record (`--at 9:15`, `--at 20m`).
- `status` is the default command. It also has a live view (`-w`), a one-line `--short` for prompts and tmux, and `--json`.
- `report` filters by name or glob, status, `--today`, `--week` and `--since`/`--until`. It can add an amount column (`--rate`) and round each task up (`--round`).
- `log` lists every session and adjustment of a task.
- `export` writes json, csv or md.
- `add`/`sub` record time adjustments with optional notes. Other editing commands: `desc`, `rename`, and `delete` (asks for confirmation).
- `undo` restores the previous version of the data. Running it again redoes.
- `config` settings: exclusive mode, date format, hourly rate, currency, rounding and color.
- `import` brings in tasks from `time-tracker-cli` (the `timer` command).
- Shell completion for zsh and bash, covering commands and task names.
- Safe storage: atomic writes, a lock against concurrent runs, data validation, schema versioning, and a data file only your user can read.

[1.1.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.1.0
[1.0.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.0.0
