# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project uses [Semantic Versioning](https://semver.org/).

## [2.0.1] - 2026-12-17

### Changed

- `tmr status` is a line per task again, with the missing hours, deadline, time left, forecast, tags and description in columns of their own instead of squeezed under each task. Columns nobody uses are left out, and a narrow window drops the least important ones first; `tmr due` and `tmr report` still show everything.

## [2.0.0] - 2026-12-17

tmr 2.0 is a rewrite in Go on [tuikit](https://github.com/arthurdaquinosilva/tuikit), the interface tmr now shares with pulse, grove and harbor. Commands, options, JSON, CSV and Markdown are the same, and so are the data file, the settings and the undo history: 1.24 and 2.0 can even use them side by side.

### Added

- `tmr ui`, a full-screen app with five views: Now, Report, Timesheet, Deadlines and Learn. It starts, pauses, edits, deletes and undoes, with keys or the mouse. `--demo` opens it with made-up tasks.
- `tmr doctor` checks the data file, its copies, the lock and the terminal, and changes nothing.
- Themes (`tmr config theme`: dark, light, colorblind, mono) and card styles (`tmr config cards`: bordered, filled), for the app and for what commands print.
- `tmr tag <task> --set` replaces a task's tags.
- Completion for fish, and completion of options and settings in every shell.
- A man page, static binaries for macOS and Linux, and a Homebrew formula. Node is no longer needed.

### Changed

- Reports, the status, timesheets and logs print in cards. `tmr status` sets a task's forecast, tags and description below it.
- `--watch` opens the app on the matching view, instead of redrawing the printed one.
- `pause`, `resume` and `cancel` refuse a second task name, instead of ignoring it.
- A date that does not exist, such as 31/02, is refused instead of becoming 3 March.
- The data file is flushed to the disk before it replaces the old one, so a power cut cannot leave an empty file.

### Removed

- The npm package, and with it Windows: releases are for macOS and Linux. On Windows, use WSL or stay on 1.24.

## [1.24.0] - 2026-12-06

### Added

- Live views scroll. A view taller than the window shows everything (the full records on a narrow window, not only the summary) and starts at the bottom, following it as it updates. Scroll with ↑↓ or j/k, PgUp/PgDn or space/b, the mouse wheel (tmux too), Home or g; End or G follows the bottom again. The hint line shows where you are (`46–60 of 74`). q quits, like Ctrl+C. Redraws still never reach the scrollback.

### Changed

- A short live view no longer drops the records to show only the summary: scrolling replaces that.
- While a live view is open it receives the mouse wheel; to select text, hold Shift (Option in iTerm2).

## [1.23.2] - 2026-12-06

### Fixed

- The test for quitting a live view no longer fails on Windows, where the test's kill() can't run the quit handler; nothing changes in tmr itself.

## [1.23.1] - 2026-12-06

### Fixed

- A live view (`--watch`) taller than the window filled the terminal's scrollback with a copy of the frame every second: the top of each frame scrolled out of view before the next redraw, and clearing the screen doesn't clear what has already scrolled. Live views now draw on the alternate screen (like `top` or `less`), never print past the bottom of the window, and on Ctrl+C print the last frame once on the normal screen.
- In a live view too short for records plus their summary, only the summary and the totals are shown, so what you watch fits. A frame still taller than the window keeps its bottom, with `↑ N more lines above` on top.

## [1.23.0] - 2026-12-06

### Added

- When a table switches to records on a narrow window, a summary follows them, right above the totals: one line per row with the columns that matter most (for the report: ID, status icon, task, duration, then Forecast, Missing, Left… while they fit). With many tasks, everything is visible at the bottom without scrolling back up. The timesheet and `tmr log` get one too; a summary that can't fit the window (or a single row) is left out.

### Changed

- The `Forecast works N tasks at once` note only shows when two or more deadlines are still ahead, the only case where it changes anything.

## [1.22.0] - 2026-12-05

### Added

- `tmr config parallel`: how many tasks you work on at once, for deadline forecasts. The forecast now schedules tasks into that many lanes (earliest deadline first, each to the lane that frees up first) instead of one queue. The default, `auto`, uses the number of timers running right now: several timers ticking together are no longer stacked one after another, and with one timer running (or none, or `exclusive` on) it is one at a time, as before. A number (`1` to `99`) fixes it.

### Changed

- "Won't fit" verdicts say what the forecast assumed: `⚑ won't fit: tasks due first need 3h 59m (2 at once)`, `(one at a time)`. When it matters, `tmr due` and the report footer add `Forecast works 4 tasks at once (the timers running now)`, or point to `tmr config parallel` when tasks queue behind each other.

### Fixed

- Four timers running together, all due at the same time with enough time left each, were reported as `⚑ won't fit: tasks due first need 12h` because their missing hours were added on top of each other. Setting deadlines one by one also gave answers that changed as later tasks got the same deadline (the first one set said it fit, the next ones didn't), which looked like `tmr due <task>` and `tmr due` disagreeing.
- `tmr due`'s footer notes wrap to the window instead of running past it.

## [1.21.2] - 2026-12-05

### Fixed

- On Windows, a command could fail with `EPERM ... db.json.lock` when another tmr command was releasing the lock at that moment. tmr now waits and retries, as it does when the lock is held.

## [1.21.1] - 2026-12-05

### Changed

- The records shown when a table doesn't fit the window keep the table's look: a box with the field names on the left, the values on the right, a ruled line between tasks and the totals at the bottom inside the box.

## [1.21.0] - 2026-12-05

### Changed

- When a table doesn't fit the window, it now switches to records, like MySQL's vertical output (`\G`): one `*** 1. row ***` block per task with one `Field: value` line per column, then the totals. This replaces the detail lines under each row from 1.20, so no column is ever squeezed, moved or split. Status first tries its short form (just the icon) to keep the table; if the table still doesn't fit, the records show it in full. This applies to the report, the timesheet, `tmr log` and `tmr tag`.

## [1.20.3] - 2026-12-05

### Fixed

- On a narrow window, the inner column lines stopped at every `↳` detail line and started again on the next row, so the table looked broken. When rows have detail lines, the table now drops its inner column lines and aligns the columns by spacing; the outer box and the header rule stay. Full-width tables keep their column lines.

## [1.20.2] - 2026-12-05

### Changed

- On a narrow window, rows stay one line as long as possible. Moving a column under its row and shortening Status to its icon now come before wrapping long text, so a description no longer turns a row into three lines while Status spends 8 columns on a word its icon already says. The timesheet still wraps a long task name before moving days with hours out of the grid.
- A column with nothing in it (`—` in every row) is the first to make room, and never takes space back from one with information.

### Fixed

- Two rare races in the data file lock, seen as an occasional failed write when many tmr commands run at once. A process could read a lock its owner had just created and not yet filled in, and crash if the lock was released at that instant. And a process judging a lock stale could delete a newer lock another process had just taken, letting two writers in at once. Locks younger than a second are now never treated as stale, only the exact lock judged stale is removed, and a process only ever releases its own lock.

## [1.20.1] - 2026-12-05

### Fixed

- A live view (`--watch`) could keep drawing at its old width after the window shrank, so the table ran past the right edge. Node only updates its idea of the window size when the terminal sends a resize signal, and some terminals and multiplexers don't send it to tmr. tmr now asks the terminal for its size on every frame.

## [1.20.0] - 2026-12-05

### Changed

- Narrow windows no longer hide anything. Columns that don't fit move under their row, labelled (`↳ Due 06/12 23:59 · Left 1d 11h`), instead of disappearing; empty values are skipped. The "Hidden to fit" note is gone.
- Long names, descriptions and tags wrap inside their cell instead of being cut with "…", at any width (the report used to cut tasks at 32 and descriptions at 40 characters even on a wide screen). `status` and `due` no longer cut them either.
- After moving columns out, the table puts back the ones that fit again, so it uses the whole window. Status shrinks to its icon only while that leaves room for a real column.
- Wrapped lines keep `✔ fits` and `1d 11h` together.
- In a narrow timesheet, days with hours move under their row as a last resort, oldest first, before the Task column gets squeezed.

### Fixed

- A word wider than its column lost its end (`docs` became `do…`). It is now split across lines.
- A writer waiting for the data file lock gives up after 15s instead of 5s, so a busy machine no longer makes a command fail.

## [1.19.0] - 2026-12-05

### Added

- `--json` on `report`, `log <task>`, `due` (the list) and `config`, alongside `status`, `sheet`, `history` and `export`.
- A welcome with the first commands to try, when you run `tmr` with nothing tracked yet.
- Typos get suggestions: `tmr log apo` asks "Did you mean "api" (t1)?", and `tmr start apu` points out the existing `api` when it creates a new task, with how to undo it.

### Changed

- `tmr --help` fits one screen: one line per command with its shortest alias, cut to the window width. `tmr help <command>` has the details and wraps to the window too.

## [1.18.0] - 2026-12-05

### Added

- `tmr edit <task> <n>` fixes one session, numbered as in `tmr log`: `--start` and `--end` move it (a clock time means that session's day, and an end before the start rolls to the next day), `--delete` removes it. Edits that would overlap another session are refused. `tmr edit <task> a1 --delete` removes an adjustment; `tmr log` now numbers adjustments a1, a2…
- Forgotten timers: a timer running 12h without a pause is flagged in `tmr st`, the report footer and `tmr start`, with the command to fix it. Set the limit with `tmr config warnAfter 9h` (`""` turns it off).
- `--at` accepts `yesterday 18:00`, `today 9:00` and `04/12 18:00`.

### Changed

- `--at 18:00` means the most recent 18:00: before 18:00 today, that is yesterday's. It used to be refused as being in the future, which made it hard to stop a timer left on overnight.
- Times from another day show their date: `since 04/12 09:00` in `tmr st`, `at 04/12 18:00` after `--at`.

## [1.17.0] - 2026-12-05

### Added

- `tmr sheet` (`ts`): a timesheet of hours per task and day, this week unless you give a range. Over two weeks it shows one column per week. Sessions past midnight are split between the days, and weekends only show when they have time.
- `--by tag` gives one row per tag. Filters (`+tag`, names, `--status`, every range), `--rate` and `--watch` work as in the report.
- `-f csv|json|md` (and `-o file`) for spreadsheets: CSV has hours as decimals and ISO dates in the header.

## [1.16.0] - 2026-12-05

### Added

- Tags. `tmr start api "REST work" +clientA` tags a task as it starts (also on `new` and `switch`). `tmr tag <task> <tags…>` adds tags, `-r` removes them and `--clear` removes all.
- `tmr r +clientA` (and `export`, `rm`) shows only the tasks with that tag.
- `tmr r --by tag` and `tmr tag` show one row per tag: tasks, how many are running, time and share. Works with every filter, `--rate` and `--watch`.
- The report gets a **Tags** column once a task has tags. Exports include them: `tags` in JSON and `status --json`, a `tags` column at the end of the CSV, and a Tags column in markdown.

### Changed

- The data file is now schema v3. Older versions of tmr refuse to open it rather than silently dropping the tags.

## [1.15.0] - 2026-12-05

### Changed

- `tmr undo` goes back as far as you need: the last 100 changes are kept, so running it again keeps undoing instead of redoing. `tmr undo 3` undoes three at once, and each undo says which command it reverted: `↶ Undid tmr rm --all -y`.

### Added

- `tmr redo [n]` puts back what undo took away (until you make a new change).
- `tmr history` lists the changes you can undo and redo, newest first, with the command that made each (`--json` too).

### Fixed

- `yesterday`, `week`, `7d` and the end of an `--until` day were an hour off on a daylight-saving change, so `--until` could miss the last hour of that day.

### Internal

- The commands are split by area into `src/commands/`. ESLint and a TypeScript check (`tsc --checkJs`) run in CI, as dev-only dependencies.
- Tests read real data files written by tmr 1.0.0, 1.4.0, 1.9.0 and 1.13.0, and check DST handling in a time zone that has it.

## [1.14.0] - 2026-12-05

### Changed

- Output fits narrow terminals instead of wrapping into a mess. When the report or log table is too wide, the least important columns are hidden (Last pause, then First start, Status shrinks to its icon, then Description, Due, Amount, Left, Missing, Forecast), and the footer says which ones: `Hidden to fit: Last pause, First start`. ID, Task and Duration always stay. Footer notes wrap inside the box.
- `status`, `due` and `log` move what doesn't fit onto an indented line below instead of letting the terminal wrap it.
- Live views (`--watch`) redraw as soon as the window is resized, and never let a line wrap.
- `COLUMNS` sets the width to fit, e.g. `COLUMNS=80 tmr r | less`. Piped output without it keeps every column.

### Fixed

- A test of `tmr due` failed when run before 18:00, because "tomorrow 18:00" was then more than a day away.

## [1.13.0] - 2026-12-04

### Changed

- The forecast is easier to read. The report has a new **Left** column: the time until the deadline (working time when `workHours` is set). Forecast is now a short verdict: `✔ fits`, `⚑ won't fit (1h short)`, `⚑ won't fit: tasks due first need 6h` (it would fit alone, but earlier deadlines take the time), or `⚑ overdue 2h`. `status`, `log`, `due` and the forecast lines show the numbers behind it: `6h 00m missing · 5h 00m left · ⚑ won't fit (1h 00m short)`.

### Fixed

- A task that already reached its target could show as not fitting because of the tasks due before it. It needs no more time, so it now always fits.
- An overdue task's missing hours were counted against every later deadline, which could flag every task at once. Overdue tasks are now only flagged themselves.

### Added

- JSON exports and `status --json` gain `leftSeconds`. The markdown export gets the Left column.

## [1.12.0] - 2026-12-04

### Changed

- The threshold is now the target of every task: the hours it should get. Deadline forecasts use the hours still missing to reach it, so you no longer need an estimate per task.
- `tmr estimate` is now `tmr target` (`estimate` and `est` still work). It gives one task its own target instead of the threshold, and `--clear` goes back to the threshold. `--target` replaces `--estimate` on `new` and `start` (the old flag still works).
- The report replaces the Estimate column with **Missing**: target minus time tracked, `✔ reached` once done, `9h 00m of 12h` for a task with its own target. It shows once any task has a target, and the footer says `target 8h per task`. Due and Forecast only show when a task has a deadline. The markdown export gets the same columns.
- The `⚑` on durations marks reaching the task's own target when it has one, otherwise the threshold.

### Added

- JSON exports and `status --json` gain `targetSeconds` (and `missingSeconds` in status). CSV gains `target_seconds` and `missing_seconds` at the end.

## [1.11.0] - 2026-12-04

### Added

- `tmr due --all <when>` (`-A`) gives every unfinished task the same deadline, and `tmr estimate --all <time>` the same estimate. `-s` limits them to some statuses (`-s idle`, `-s running,paused`). With `--clear`, they clear it on all those tasks. Bad input changes nothing, and `tmr undo` reverts the whole change.
- `tmr due` (or `tmr est`) with no task lists every unfinished task with a deadline or an estimate, earliest deadline first, with its forecast.

## [1.10.0] - 2026-12-04

### Added

- Deadlines and estimates. `tmr due <task> <when>` sets a deadline (`18:00`, `tomorrow`, `"fri 18:00"`, `"05/12 18:00"`, `2026-12-05`, `3d` from now). `tmr estimate <task> <time>` sets how much work the task needs. `tmr new` and `tmr start` take `--due` and `--estimate` too.
- A forecast tells you whether each task will make its deadline: `on track · 3h spare`, `⚑ 1h short`, `⚑ overdue 2h`, or `done on time` / `done 1h late`. It assumes you work on one task at a time, earliest deadline first, from now. `report` gets Estimate, Due and Forecast columns once any task has a deadline or an estimate, and a footer counting the deadlines at risk. `status` and `log` show the forecast too.
- `tmr config workHours 09:00-18:00` makes the forecast count only those hours of each day.
- Exports gain `due`, `estimateSeconds`, `remainingSeconds`, `forecast` and `slackSeconds` in json, `due`, `estimate_seconds` and `forecast` at the end of csv, and the three columns in md. `status --json` gains `due`, `estimateSeconds`, `forecast` and `slackSeconds`.

## [1.9.0] - 2026-12-04

### Added

- `report` (and `report --watch`) draws a line between unfinished tasks (running, paused, idle) and finished ones. It only appears with the default status order and when both groups are shown.

## [1.8.1] - 2026-12-04

### Changed

- The report's First start and Last pause columns always show the date with the time (`04/12 00:01`). Before, today's times showed only the hour, so rows on either side of midnight looked different and could be misread.

## [1.8.0] - 2026-12-04

### Changed

- `report` (and its live view `report --watch`) replaces the Dates column with **First start** and **Last pause**. Times from today show as just the hour (`12:13`), and older ones with the date (`03/12 21:40`). Tasks that never started or were never paused show `—`. The markdown export gets the same two columns, always with the date.

## [1.7.0] - 2026-12-04

### Added

- `tmr log` shows when a task was first started and last paused (`first started 03/12 12:13 · last paused 04/12 00:41`, or `not started yet` / `never paused`).
- JSON and CSV exports gain `firstStart` / `first_start` and `lastPause` / `last_pause`. CSV also gains an `id` column. New CSV columns go at the end, so scripts that read the old ones by position keep working.
- The markdown export has an ID column and flags durations at or above the threshold with `⚑`.
- `export` takes `--rate` and `--round` like `report`. They round the durations and add an amount (an Amount column in md and csv, `amount` in json). JSON also gains `overThreshold`.

## [1.6.2] - 2026-12-03

1.6.1 was tagged but never released: a test that depended on the time of day failed in CI. 1.6.2 contains the same change with that test fixed.

### Changed

- Durations over the threshold now always get the `⚑` flag, also in the terminal with color on (red + ⚑). Before, the flag only appeared when color was off, so it showed up in copied output but not on screen.

## [1.6.0] - 2026-12-03

### Added

- `tmr config threshold 8h`: durations at or above the threshold show in red in `status`, `report` and `log`, with a `⚑` marker instead when color is off. It compares against the number shown, so `tmr r --today` flags tasks over the threshold today. Set or change it at any time: running tasks and open live views (`st -w`, `r -W`) pick it up within a second. `status --json` gains `overThreshold`.

## [1.5.0] - 2026-12-03

### Added

- Every task has a short id (`t1`, `t2`, …), shown in `status`, `report`, `log`, `export` and every command's output. Type it anywhere a task name goes: `tmr up t1`, `tmr pause t1`, `tmr add t2 15m`. Ids never change and are never reused. Existing tasks get ids in the order they were created.
- `add --all` / `sub --all` (`-A`) add or subtract the same time on every unfinished task, or only the statuses given with `-s`. It's all or nothing: if any task would go below zero, nothing changes. `tmr undo` reverts the whole batch.

### Changed

- The data file moves to schema v2 (it stores the ids). Older versions of tmr will refuse to open it and ask to be upgraded, instead of silently dropping the ids.
- Names that look like ids (`t1`, `T12`) are reserved and can't be used for new tasks.

## [1.4.0] - 2026-12-03

### Added

- `start --all` (`-A`) starts every paused and idle task at once. Finished tasks stay finished. It works with `--at`, and refuses to run when exclusive mode is on.

## [1.3.0] - 2026-12-03

### Added

- `new <task> [description]` (aliases `create`, `n`) creates a task without starting it. It stays idle until `tmr start`. Creating a name that already exists is an error that says how to start it.

## [1.2.1] - 2026-12-01

### Fixed

- `tmr help delete` described the range options as "time tracked in" the range. They now say "tasks that started in" it, which is what delete matches.
- The command list in `tmr --help` now mentions the live views (`-w`/`-W`) and `resume -A`.

## [1.2.0] - 2026-12-01

### Added

- `resume --all` (`-A`) resumes every task the last pause stopped together, so `tmr pause` / `tmr up --all` pauses and resumes everything at once. Tasks paused earlier on their own stay paused.
- `delete` takes a range: `--today`, `--week`, `--month`, `--last 1h`, or `--since`/`--until`. A range matches tasks that *started* in it, so older tasks you worked on in that range are never deleted. The confirmation lists when each task started.
- New filters for `report`, `export` and `delete`: `--month` (`-m`) and `--last <dur>` (`-l`, a rolling window such as `2h`).
- `--since`/`--until` also accept times: `10:30`, `"2026-11-21 10:30"`, or `2h` (two hours ago).

### Changed

- Giving two ranges at once (e.g. `--today --month`) or an `--until` before `--since` is now an error instead of silently using one of them.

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

[2.0.1]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v2.0.1
[2.0.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v2.0.0
[1.9.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.9.0
[1.8.1]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.8.1
[1.8.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.8.0
[1.7.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.7.0
[1.6.2]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.6.2
[1.6.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.6.0
[1.5.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.5.0
[1.4.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.4.0
[1.3.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.3.0
[1.2.1]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.2.1
[1.2.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.2.0
[1.1.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.1.0
[1.0.0]: https://github.com/arthurdaquinosilva/tmr/releases/tag/v1.0.0
