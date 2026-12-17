# tmr

[![ci](https://github.com/arthurdaquinosilva/tmr/actions/workflows/ci.yml/badge.svg)](https://github.com/arthurdaquinosilva/tmr/actions/workflows/ci.yml)

A time tracker for the terminal: what is **running**, **paused**, **idle** or **finished**, how long it has taken, and whether it will make its deadline. Short commands for the shell, and a full-screen app, `tmr ui`.

![tmr ui: the timers running now](docs/now.svg)

tmr shares its look with [pulse](https://github.com/arthurdaquinosilva/pulse), [grove](https://github.com/arthurdaquinosilva/grove) and [harbor](https://github.com/arthurdaquinosilva/harbor) through [tuikit](https://github.com/arthurdaquinosilva/tuikit). What the commands print looks the same:

```
╭─ Report ────────────────────────────────────────────────────────────────────────────────╮
│                                                                                         │
│  ID  Status      Task             Description    First start  Last pause      Duration  │
│  t1  ● running   Database Task    index tuning   17/12 10:05       —       00h 36m 00s  │
│  t3  ‖ paused    C Compiler Task  —              17/12 10:21  17/12 10:36  00h 15m 00s  │
│  t2  ○ idle      Git Task         —                   —            —       00h 13m 00s  │
│                                                                                         │
│  t4  ✔ finished  Redis Task       caching layer  17/12 10:31  17/12 10:41  00h 10m 00s  │
│                                                                                         │
│  4 tasks · ● 1 running · ‖ 1 paused · ○ 1 idle · ✔ 1 finished        Total 01h 14m 00s  │
╰─────────────────────────────────────────────────────────────────────────────────────────╯
```

## Install

With Homebrew, on macOS or Linux:

```sh
brew tap arthurdaquinosilva/tap
brew trust arthurdaquinosilva/tap      # Homebrew 7 asks before loading a third-party tap
brew install tmr                       # brew upgrade tmr for new releases
```

Or download a binary from the [releases](https://github.com/arthurdaquinosilva/tmr/releases) (static, for macOS and Linux on Intel and ARM; `SHA256SUMS` lists their checksums).

From source, with Go 1.21 or newer, which downloads the exact toolchain tmr asks for by itself. Build as yourself, then install with sudo, which only copies files:

```sh
make && sudo make install          # /usr/local/bin/tmr and its man page
make install PREFIX=~/.local       # or without sudo, if ~/.local/bin is on your PATH
```

**Coming from tmr 1.x** (the Node version)? Remove it with `npm uninstall -g tmr`, or whichever comes first on your `PATH` runs. Your tasks, settings and undo history stay where they are and work as they did.

Coming from `timer` (time-tracker-cli)? Run `tmr import` to copy your tasks over. It only reads the old data, so `timer` keeps working.

## The app

```sh
tmr ui                  # or tmr st -w, tmr r -W, tmr sheet -W, tmr log api -w to open on one view
tmr ui --demo           # made-up tasks, to look around
```

- **Now** (1): the clock that is running, today's total and the days of the week, and the tasks running and paused (`a` for all).
- **Report** (2): every task over a period (`r`), by task or by tag (`b`), in the order you like (`o`).
- **Timesheet** (3): hours per task and day. `[` and `]` go through the weeks, `v` shows a month.
- **Deadlines** (4): what will fit before it is due, and why not.
- **Learn** (5): how tmr counts time, and what each number means.

`space` starts or pauses the selected task, `n` makes a new one, `f` finishes it, `enter` shows its sessions, `/` filters, `u` undoes, and `?` lists every key. Each key runs a tmr command, so the app and the shell do the same things, and share one undo history. Changes made in another terminal show up within a second. Quitting stops nothing: timers keep running.

![tmr ui: the report of the week](docs/report.svg)

`T` goes through the themes: dark, light, colorblind and mono. `tmr config theme light` keeps one, and `tmr config cards filled` draws cards on a background instead of a border.

## Everyday use

```sh
tmr start "Database Task" "index tuning"   # s   — start (or resume); the rest is the description
tmr new "Redis Task" "caching layer"       # n   — create without starting (idle until you start it)
tmr start --all                            # s -A — start every paused and idle task
tmr switch "Git Task"                      # sw  — pause what's running, start this
tmr pause "Git Task"                       # p   — pause one task…
tmr pause                                  #     …or everything running
tmr resume                                 # up  — no task = the last one paused
tmr resume --all                           # up -A — every task the last `tmr pause` stopped
tmr finish                                 # f   — no task = the one running
tmr                                        # status: running/paused tasks + today's total
tmr st -w                                  # live: the app, open on what is running
```

Every task has a short id (`t1`, `t2`, …) shown in `tmr st` and `tmr report`. You can type it anywhere a task name goes: `tmr up t1`, `tmr pause t1`, `tmr log t3`, `tmr add t2 15m`. Ids never change and are never reused, even after a task is deleted.

Task names are case-insensitive. Quote them if they contain spaces.

### Fixing mistakes

```sh
tmr start api --at 9:15        # started at 9:15 today
tmr pause --at 20m             # stopped 20 minutes ago
tmr pause api --at 18:00       # the most recent 18:00 (yesterday's, if it's morning now)
tmr pause --at "yesterday 18:00"   # also: "04/12 18:00", "2026-12-04 18:00"
tmr edit api 3 --end 18:00     # fix session 3 (numbers from tmr log); 18:00 on that session's day
tmr edit api 2 --start 9:15 --end 12:30
tmr edit api 4 --delete        # or an adjustment: tmr edit api a1 --delete
tmr cancel                     # throw away a session started by mistake
tmr add api 1h "meeting"       # log time without a timer
tmr sub api 15m "long lunch"
tmr add --all 30m "standup"    # same time on every unfinished task (-A)
tmr sub -A 1h -s running       # only the running ones; all or nothing
tmr undo                       # undo the last change; again to go further back
tmr undo 3                     # the last 3 changes at once
tmr redo                       # put back what undo took away
tmr history                    # every change you can undo, with the command that made it
```

### Forgotten timers

A timer that has run 12 hours without a pause was probably left on. `tmr st`, the report footer and `tmr start` flag it with the command to fix it:

```
⚠ api has been running 1d 03h, since 04/12 09:00. Forgot to pause? tmr pause t1 --at <when you stopped>
```

Change the limit with `tmr config warnAfter 9h`, or turn it off with `tmr config warnAfter ""`.

## Tags

Tag tasks by client, project or anything else, then report on them.

```sh
tmr start api "REST work" +clientA +billable   # +word is a tag; the rest is the description
tmr tag docs clientA                           # tag an existing task (+ is optional here)
tmr tag api -r billable                        # remove a tag (--clear removes all, --set replaces them)
tmr tag                                        # time per tag (same as tmr r --by tag)
tmr r +clientA --month --rate 80               # only tasks tagged +clientA
tmr r --by tag --week                          # one row per tag, with its share of the time
```

Tags ignore case (`+ClientA` and `+clienta` are the same tag). A task with several tags counts in each tag's row, and once in the total.

## Reports

```sh
tmr report                     # r / ls — every task, running first
tmr r db                       # name filter: substring, or glob like "client-*"
tmr r --today                  # time tracked today only (-w for this week)
tmr r --month                  # this month (-m); --last 2h for a rolling window
tmr r -s running,paused        # by status
tmr r --since 01/11 --until 15/11 --rate 80 --round 15m   # billing view
tmr log api                    # every session and adjustment; header shows first start and last pause
tmr export -f md --week        # json (default), csv, md; -o file
tmr e -f md --since month --rate 80 --round 15m -o invoice.md   # md table with ids, ⚑ and amounts
```

### Timesheet

```sh
tmr sheet                      # ts — hours per task and day, this week
tmr ts --last 7d               # any range; over two weeks, one column per week
tmr ts +clientA --month        # one tag
tmr ts --by tag                # one row per tag
tmr ts -f csv -o week.csv      # hours as decimals, ready for a spreadsheet (also json, md)
```

```
╭─ Timesheet ──────────────────────── since 01/12 until 04/12 ─╮
│                                                              │
│  Task     Tue 01/12  Wed 02/12  Thu 03/12  Fri 04/12  Total  │
│  api t1        3:30          ·       2:00       1:15   6:45  │
│  docs t2          ·       1:45          ·          ·   1:45  │
│                                                              │
│  Total         3:30       1:45       2:00       1:15   8:30  │
╰──────────────────────────────────────────────────────────────╯
```

Sessions that run past midnight are split between the two days. Weekends only show when they have time.

### Narrow windows

Reports never leave anything out. When a table is too wide for the window, each task becomes a block with a `Field  value` line per column, and a summary follows with one line per task and the columns that matter most. Output to a pipe keeps every column unless you set `COLUMNS`. `tmr status` and `tmr ui` are for a quick look, so they drop the least useful columns first instead.

## Targets and deadlines

The threshold is the number of hours every task should get. Add a deadline, and tmr tells you whether you'll get those hours in before it.

```sh
tmr config threshold 8h        # every task should get 8h
tmr due api "05/12 18:00"      # also: 18:00, tomorrow, "fri 18:00", 2026-12-05, 3d (from now)
tmr target big 12h             # this task needs 12h instead (est still works as an alias)
tmr target big --clear         # back to the threshold
tmr new docs --due fri --target 4h     # both at once (also on tmr start)
tmr due api                    # show the deadline and the forecast
tmr due api --clear            # remove the deadline
tmr due --all "fri 18:00"      # -A: same deadline on every unfinished task
tmr target -A 4h -s idle       # same own target on just the idle ones
tmr due -A --clear             # clear every deadline (tmr undo reverts it)
tmr due                        # list deadlines, missing hours and forecasts
```

A date without a time means the end of that day (23:59). Once tasks have a target, `tmr report` gets a **Missing** column: the target minus the time tracked, `✔ reached` once it's done, and `9h 00m of 12h` for a task with its own target. Durations that reach the target get `⚑`. Tasks with a deadline add **Due**, **Left** (time until the deadline) and **Forecast** columns:

```
Task    Missing  Due             Left  Forecast
Docs  ✔ reached  04/12 22:30   2h 00m  ✔ fits
API      6h 00m  05/12 01:30   5h 00m  ⚑ won't fit (1h 00m short)
Web      2h 00m  05/12 02:30   6h 00m  ⚑ won't fit: tasks due first need 6h 00m (one at a time)
Big      9h 00m  05/12 16:30  20h 00m  ✔ fits
Late     8h 00m  04/12 18:30        —  ⚑ overdue 2h 00m
```

| Forecast | Meaning |
| --- | --- |
| `✔ fits` | the missing hours fit in the time left, after the tasks due before it |
| `⚑ won't fit (1h short)` | you need that much more time than you have |
| `⚑ won't fit: tasks due first need 6h (one at a time)` | it would fit alone, but tasks due earlier take that time first; the brackets say how many tasks the forecast assumed you work on at once |
| `⚑ overdue 2h` | the deadline passed and the task isn't finished |
| `no target` | set a threshold or a target to get a forecast |
| `done on time` / `done 1h late` | finished tasks, compared with their deadline |

The forecast works tasks earliest deadline first, starting now, one at a time unless you work on several at once. That's why Web above doesn't fit: API is due first and needs 6h of its 6h left.

If you run several timers together (`exclusive` off), the forecast counts them side by side: by default (`parallel auto`) it works as many tasks at once as there are timers running right now, so four tasks ticking together, each 4h short with 7h left, all fit. With one timer running (or none) that is one at a time. To fix the number instead, set it: `tmr config parallel 2` works every task in two lanes, each task going to the lane that frees up first; `tmr config parallel 1` is always one at a time. When it matters, `tmr due` and the report footer say what the forecast assumed (`Forecast works 4 tasks at once (the timers running now)`). A task with nothing missing always fits, and an overdue task is only flagged, so its hours don't count against later deadlines. `tmr st`, `tmr log` and `tmr due` show the same numbers (`6h 00m missing · 5h 00m left · ⚑ won't fit (1h 00m short)`), and the report footer counts the deadlines at risk.

By default every hour until the deadline counts, nights included. To count only your working hours, set them: `tmr config workHours 09:00-18:00`. Left then shows working time.

## Editing

```sh
tmr desc api "REST endpoints"  # d — show or set the description (--clear to remove)
tmr rename api "API v2"        # mv
tmr rm "tmp-*"                 # asks first; -y to skip, --status finished, --all
tmr rm --today                 # tasks that started today (older tasks you worked on today are kept)
tmr rm --last 1h               # tasks started in the last hour
tmr rm --month -s finished     # finished tasks started this month
tmr rm --since 01/11 --until 15/11      # custom range of days
tmr rm --since 9:00 --until 10:30       # custom range of hours (today)
```

## Settings

```sh
tmr config                     # show everything
tmr config exclusive true      # only one task runs at a time
tmr config dateFormat iso      # dd/mm (default) | mm/dd | iso
tmr config rate 50             # default hourly rate in reports
tmr config currency R$
tmr config round 15m           # round each task up in reports
tmr config threshold 8h        # hours each task should get: Missing column, forecasts, ⚑ once reached ("" = off)
tmr config workHours 09:00-18:00   # deadline forecasts count only these hours ("" = all day)
tmr config parallel 2          # deadline forecasts: tasks worked at once (auto = the timers running now)
tmr config warnAfter 12h       # flag a timer running this long without a pause ("" = off)
tmr config theme light         # dark | light | colorblind | mono
tmr config cards filled        # bordered | filled
tmr config round --unset       # back to the default
```

## Integrations

```sh
tmr st --short                 # "● Database Task 00:12:03" (empty when nothing runs)
tmr st --json                  # machine-readable status
tmr r --json                   # also: log <task> --json, due --json, sheet --json, history --json, config --json
```

Two ways to use the short status:

- **tmux:** add `set -g status-right '#(tmr st --short)'` and `set -g status-interval 1`.
- **zsh prompt:** add `RPROMPT='$(tmr st --short)'` (needs `setopt prompt_subst`).

**Shell completion** for commands, options and task names (Homebrew installs it for you):

```sh
echo 'source <(tmr completion zsh)' >> ~/.zshrc    # after compinit
echo 'eval "$(tmr completion bash)"' >> ~/.bashrc
tmr completion fish > ~/.config/fish/completions/tmr.fish
```

## Data

- **Location:** `~/.config/tmr/db.json`. It honours `XDG_CONFIG_HOME`, and you can set `TMR_HOME` to use another folder.
- **Safe writes:** writes are atomic, and a lock stops two `tmr` processes from overwriting each other.
- **Undo:** the last 100 changes are kept in `history/`, each labelled with the command that made it (`tmr history`). The previous version is also in `db.json.bak`.
- **Privacy:** the file can only be read by your user.
- **Something odd?** `tmr doctor` checks the file, its copies, the lock and the terminal, and says what it finds. It changes nothing.
- **Plain JSON:** the file is easy to back up, sync or inspect.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Usage or task error, such as an unknown task or invalid time |
| `2` | Unexpected error (a bug, please open an issue) |

Color is turned off automatically when output isn't a terminal. You can also turn it off with `NO_COLOR`, `--no-color` or `tmr config color never`.

## Development

```sh
make run              # build, and open the app with made-up tasks
make check            # gofmt, vet, tests
TMR_HOME=/tmp/tmr-dev ./bin/tmr start test   # play without touching your data
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for how the code is organised and how releases work, and [SECURITY.md](SECURITY.md) to report a vulnerability.

## License

[MIT](LICENSE)
