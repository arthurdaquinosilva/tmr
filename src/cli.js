import { parseArgs } from 'node:util';
import { readFileSync } from 'node:fs';

import * as cmd from './commands/index.js';
import { StoreError, load, save, withLock } from './store.js';
import { TaskError } from './tasks.js';
import { InputError } from './time.js';
import { c, clip, fail, pad, setColor, termWidth, wrapText } from './ui.js';

const pkg = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8'));

const PLAN_OPTIONS = {
  due: { type: 'string', arg: '<when>', desc: 'Deadline: 18:00, tomorrow, "fri 18:00", "05/12 18:00", 3d (from now)' },
  target: { type: 'string', arg: '<dur>', desc: 'Hours this task should get, if not the threshold, e.g. 12h' },
  estimate: { type: 'string', arg: '<dur>', desc: 'Same as --target (older name)' },
};

const AT = { type: 'string', short: 'a', arg: '<time>', desc: 'When it happened: 10:30, 15m (= 15 min ago), "2026-11-21 10:30"' };
const FILTERS = {
  status: { type: 'string', short: 's', arg: '<list>', desc: 'Only these statuses: running,paused,idle,finished' },
  today: { type: 'boolean', short: 't', desc: 'Only time tracked today' },
  week: { type: 'boolean', short: 'w', desc: 'Only time tracked this week' },
  month: { type: 'boolean', short: 'm', desc: 'Only time tracked this month' },
  last: { type: 'string', short: 'l', arg: '<dur>', desc: 'Only the last <dur>, up to now: 1h, 30m, 2d' },
  since: { type: 'string', arg: '<when>', desc: 'From: today, yesterday, week, month, 7d, 21/11, 2026-11-01, 10:30, "2026-11-21 10:30", 2h (ago)' },
  until: { type: 'string', arg: '<when>', desc: 'Up to: a date (includes that whole day) or a time like --since' },
  sort: { type: 'string', arg: '<by>', desc: 'status (default), recent, name, time' },
};

const ADJUST_OPTIONS = {
  all: { type: 'boolean', short: 'A', desc: 'Every unfinished task (then give only <time> [note])' },
  status: { type: 'string', short: 's', arg: '<list>', desc: 'With --all: only these statuses, e.g. running or finished' },
};

// delete matches tasks by when they *started*, so its range options read differently.
const DELETE_FILTERS = {
  ...FILTERS,
  today: { ...FILTERS.today, desc: 'Only tasks that started today' },
  week: { ...FILTERS.week, desc: 'Only tasks that started this week' },
  month: { ...FILTERS.month, desc: 'Only tasks that started this month' },
  last: { ...FILTERS.last, desc: 'Only tasks that started in the last <dur>: 1h, 30m, 2d' },
  since: { ...FILTERS.since, desc: 'Only tasks that started from: a date, 10:30, "2026-11-21 10:30", 2h (ago)' },
  until: { ...FILTERS.until, desc: 'Only tasks that started up to: a date (whole day) or a time' },
};

export const COMMANDS = [
  // Tracking
  {
    group: 'Tracking',
    name: 'start', aliases: ['s'], args: '<task> [description...] [+tag...]',
    summary: 'Start a task (resumes it if it already exists; -A = every paused and idle task)',
    options: {
      at: AT,
      exclusive: { type: 'boolean', short: 'x', desc: 'Pause every other running task first' },
      all: { type: 'boolean', short: 'A', desc: 'Start every paused and idle task (finished ones stay finished)' },
      ...PLAN_OPTIONS,
    },
    run: cmd.start,
    examples: ['tmr start "Database Task" "index tuning"', 'tmr s api --at 9:15', 'tmr s api -x', 'tmr start --all', 'tmr s api --due "fri 18:00" --target 12h'],
  },
  {
    group: 'Tracking',
    name: 'new', aliases: ['create', 'n'], args: '<task> [description...] [+tag...]',
    summary: 'Create a task without starting it (it stays idle)',
    options: PLAN_OPTIONS,
    min: 1, run: cmd.create,
    examples: ['tmr new "Database Task" "index tuning"', 'tmr n api && tmr start api', 'tmr n api --due "05/12 18:00" --target 12h'],
  },
  {
    group: 'Tracking',
    name: 'switch', aliases: ['sw'], args: '<task> [description...]',
    summary: 'Pause whatever is running and start/resume this task',
    options: { at: AT }, min: 1, run: cmd.switchTo,
    examples: ['tmr switch "Git Task"'],
  },
  {
    group: 'Tracking',
    name: 'pause', aliases: ['p'], args: '[task]',
    summary: 'Pause a task (no task = pause everything running)',
    options: { at: AT }, run: cmd.pause,
    examples: ['tmr pause', 'tmr p api --at 15m'],
  },
  {
    group: 'Tracking',
    name: 'resume', aliases: ['unpause', 'up'], args: '[task]',
    summary: 'Resume a paused task (no task = the last one paused, -A = all paused together)',
    options: { at: AT, all: { type: 'boolean', short: 'A', desc: 'Resume every task paused together last time (e.g. by tmr pause)' } },
    run: cmd.resume,
    examples: ['tmr resume', 'tmr up api', 'tmr pause && tmr up --all'],
  },
  {
    group: 'Tracking',
    name: 'finish', aliases: ['f', 'stop'], args: '[task] [description...]',
    summary: 'Mark a task as finished (no task = the one running)',
    options: { at: AT }, run: cmd.finish,
    examples: ['tmr finish api "shipped v2"', 'tmr f'],
  },
  {
    group: 'Tracking',
    name: 'cancel', aliases: ['discard'], args: '[task]',
    summary: 'Throw away the running session (started by mistake)',
    run: cmd.cancel,
  },
  {
    group: 'Tracking',
    name: 'status', aliases: ['st'], args: '',
    summary: 'What is running and paused right now (default command, -w = live)',
    options: {
      watch: { type: 'boolean', short: 'w', desc: 'Live view, refreshes every second' },
      all: { type: 'boolean', short: 'A', desc: 'Include idle and finished tasks' },
      short: { type: 'boolean', desc: 'One line for shell prompts / tmux (empty when idle)' },
      json: { type: 'boolean', desc: 'Machine-readable output' },
    },
    max: 0, run: cmd.status, readOnly: true,
    examples: ['tmr', 'tmr st -w', 'tmr st --short', 'tmr st --json | jq .today'],
  },
  // Reports
  {
    group: 'Reports',
    name: 'report', aliases: ['r', 'list', 'ls'], args: '[filter]',
    summary: 'Table of tasks with status, dates and durations (-W = live)',
    options: {
      ...FILTERS,
      rate: { type: 'string', arg: '<n>', desc: 'Hourly rate, adds an Amount column' },
      round: { type: 'string', arg: '<dur>', desc: 'Round each task up, e.g. 15m' },
      by: { type: 'string', arg: '<what>', desc: 'task (default) or tag: one row per tag' },
      json: { type: 'boolean', desc: 'Machine-readable output (same as export -f json)' },
      watch: { type: 'boolean', short: 'W', desc: 'Live view, clocks update every second (-w is --week)' },
    },
    max: 1, run: cmd.report, readOnly: true,
    examples: ['tmr report', 'tmr r db', 'tmr r +clientA', 'tmr r --by tag --month', 'tmr r --today', 'tmr r -s running,paused', 'tmr r "client-*" --since month --rate 80 --round 15m', 'tmr r --today --watch'],
  },
  {
    group: 'Reports',
    name: 'sheet', aliases: ['ts', 'timesheet'], args: '[filter]',
    summary: 'Timesheet: hours per task and day, this week unless a range is given',
    options: {
      ...FILTERS,
      by: { type: 'string', arg: '<what>', desc: 'task (default) or tag: one row per tag' },
      rate: { type: 'string', arg: '<n>', desc: 'Hourly rate, adds an Amount column' },
      format: { type: 'string', short: 'f', arg: '<fmt>', desc: 'Print as json, csv (hours as decimals) or md' },
      json: { type: 'boolean', desc: 'Same as --format json' },
      output: { type: 'string', short: 'o', arg: '<file>', desc: 'With --format: write to a file' },
      watch: { type: 'boolean', short: 'W', desc: 'Live view, updates every second (-w is --week)' },
    },
    max: 1, run: cmd.sheet, readOnly: true,
    examples: ['tmr sheet', 'tmr ts --last 7d', 'tmr ts --month          # one column per week', 'tmr ts +clientA --since 01/12 --until 15/12', 'tmr ts --by tag', 'tmr ts -f csv -o week.csv'],
  },
  {
    group: 'Reports',
    name: 'log', aliases: ['l'], args: '<task>',
    summary: 'Every session and adjustment of a task (-w = live)',
    options: { watch: { type: 'boolean', short: 'w', desc: 'Live view, clocks update every second' }, json: { type: 'boolean', desc: 'Machine-readable output' } },
    min: 1, max: 1, run: cmd.log, readOnly: true,
    examples: ['tmr log api', 'tmr l api -w'],
  },
  {
    group: 'Reports',
    name: 'export', aliases: ['e'], args: '[filter]',
    summary: 'Export tasks as json, csv or md',
    options: {
      format: { type: 'string', short: 'f', arg: '<fmt>', desc: 'json (default), csv, md' },
      output: { type: 'string', short: 'o', arg: '<file>', desc: 'Write to a file instead of stdout' },
      ...FILTERS,
      rate: { type: 'string', arg: '<n>', desc: 'Hourly rate, adds an amount (Amount column in md/csv)' },
      round: { type: 'string', arg: '<dur>', desc: 'Round each task up, e.g. 15m' },
    },
    max: 1, run: cmd.exportTasks, readOnly: true,
    examples: ['tmr export -f md --week', 'tmr e -f md --today -o today.md', 'tmr e -f md --since month --rate 80 --round 15m', 'tmr e -f csv -o hours.csv'],
  },
  // Planning
  {
    group: 'Planning',
    name: 'due', aliases: ['deadline'], args: '[task] [when...]',
    summary: 'Show or set a deadline (no task = list them, -A = every unfinished task)',
    options: {
      clear: { type: 'boolean', desc: 'Remove the deadline' },
      all: { type: 'boolean', short: 'A', desc: 'Every unfinished task (then give only <when>)' },
      status: { type: 'string', short: 's', arg: '<list>', desc: 'With --all: only these statuses, e.g. running or idle' },
      json: { type: 'boolean', desc: 'With no task: the list as JSON' },
    },
    run: cmd.due,
    examples: ['tmr due api "05/12 18:00"', 'tmr due t3 fri 18:00', 'tmr due api tomorrow', 'tmr due api 3d', 'tmr due api --clear', 'tmr due --all "fri 18:00"', 'tmr due -A tomorrow -s idle', 'tmr due', 'tmr config parallel 2   # forecast 2 tasks worked at once'],
  },
  {
    group: 'Planning',
    name: 'target', aliases: ['estimate', 'est'], args: '[task] [time]',
    summary: 'Give a task its own target instead of the threshold, e.g. 12h (-A = all)',
    options: {
      clear: { type: 'boolean', desc: 'Go back to the threshold' },
      all: { type: 'boolean', short: 'A', desc: 'Every unfinished task (then give only <time>)' },
      status: { type: 'string', short: 's', arg: '<list>', desc: 'With --all: only these statuses, e.g. running or idle' },
    },
    run: cmd.estimate,
    examples: ['tmr config threshold 8h   # the target of every task', 'tmr target api 12h', 'tmr target t3', 'tmr target api --clear', 'tmr target'],
  },
  // Editing
  {
    group: 'Editing',
    name: 'desc', aliases: ['d', 'description'], args: '<task> [text...]',
    summary: 'Show or set the description of a task',
    options: { clear: { type: 'boolean', desc: 'Remove the description' } },
    min: 1, run: cmd.describe,
  },
  {
    group: 'Editing',
    name: 'edit', aliases: ['ed'], args: '<task> <n|aN>',
    summary: 'Fix a session from tmr log: move its start/end, or --delete it',
    options: {
      start: { type: 'string', arg: '<time>', desc: 'New start: 9:00 (that day), "04/12 9:00", 15m (ago)' },
      end: { type: 'string', arg: '<time>', desc: 'New end; also closes a running session' },
      delete: { type: 'boolean', desc: 'Delete the session or adjustment' },
    },
    min: 2, max: 2, run: cmd.edit,
    examples: ['tmr log api                      # see the numbers', 'tmr edit api 3 --end 18:00', 'tmr edit t1 2 --start 9:15 --end 12:30', 'tmr edit api 4 --delete', 'tmr edit api a1 --delete'],
  },
  {
    group: 'Editing',
    name: 'tag', aliases: ['tags'], args: '[task] [tags...]',
    summary: 'Tag a task (no task = every tag with its time; filter reports with +tag)',
    options: {
      remove: { type: 'boolean', short: 'r', desc: 'Remove these tags instead' },
      clear: { type: 'boolean', desc: 'Remove every tag of the task' },
      ...FILTERS,
    },
    run: cmd.tag,
    examples: ['tmr tag api clientA billable', 'tmr start api "REST work" +clientA', 'tmr tag api -r billable', 'tmr tag                 # time per tag', 'tmr tag --month', 'tmr r +clientA --month --rate 80'],
  },
  {
    group: 'Editing',
    name: 'rename', aliases: ['mv'], args: '<task> <new name...>',
    summary: 'Rename a task',
    min: 2, run: cmd.rename,
  },
  {
    group: 'Editing',
    name: 'add', aliases: [], args: '<task> <time> [note...]',
    summary: 'Add time to a task, e.g. 1h30m (creates it if needed; -A = all unfinished)',
    options: ADJUST_OPTIONS,
    min: 1, run: cmd.add,
    examples: ['tmr add api 1h30m "meeting, forgot to start"', 'tmr add t3 15m', 'tmr add --all 30m "standup"', 'tmr add -A 10m -s running'],
  },
  {
    group: 'Editing',
    name: 'sub', aliases: ['subtract'], args: '<task> <time> [note...]',
    summary: 'Subtract time from a task (-A = every unfinished task)',
    options: ADJUST_OPTIONS,
    min: 1, run: cmd.subtract,
    examples: ['tmr sub api 15m "long lunch"', 'tmr sub t3 5m', 'tmr sub --all 1h "lunch, forgot to pause"'],
  },
  {
    group: 'Editing',
    name: 'delete', aliases: ['del', 'rm'], args: '[task|filter]',
    summary: 'Delete tasks by name, status or range (asks first)',
    options: {
      all: { type: 'boolean', desc: 'Delete every task' },
      yes: { type: 'boolean', short: 'y', desc: 'Do not ask for confirmation' },
      ...DELETE_FILTERS,
    },
    max: 1, run: cmd.remove,
    examples: ['tmr rm "Redis Task"', 'tmr rm --status finished', 'tmr rm "tmp-*" -y', 'tmr rm --today', 'tmr rm --last 1h', 'tmr rm --month -s finished', 'tmr rm --since 01/11 --until 15/11', 'tmr rm --since 9:00 --until 10:30'],
  },
  {
    group: 'Editing',
    name: 'undo', aliases: [], args: '[n]',
    summary: 'Undo the last change, or the last n (run again to go further back)',
    max: 1, run: cmd.undo, noDb: true,
    examples: ['tmr undo', 'tmr undo 3', 'tmr history'],
  },
  {
    group: 'Editing',
    name: 'redo', aliases: [], args: '[n]',
    summary: 'Redo what undo undid',
    max: 1, run: cmd.redo, noDb: true,
  },
  {
    group: 'Editing',
    name: 'history', aliases: ['hist'], args: '',
    summary: 'The changes you can undo and redo, newest first',
    options: { json: { type: 'boolean', desc: 'Machine-readable output' } },
    max: 0, run: cmd.history, noDb: true, readOnly: true,
  },
  // Setup
  {
    group: 'Setup',
    name: 'config', aliases: ['configure', 'configuration'], args: '[key] [value]',
    summary: 'Show or change settings',
    options: { unset: { type: 'boolean', desc: 'Reset the key to its default' }, json: { type: 'boolean', desc: 'Machine-readable output' } },
    max: 2, run: cmd.config,
    examples: ['tmr config', 'tmr config exclusive true', 'tmr config rate 50', 'tmr config parallel 2', 'tmr config round --unset'],
  },
  {
    group: 'Setup',
    name: 'import', aliases: [], args: '[file]',
    summary: 'Import tasks from the old `timer` (time-tracker-cli)',
    options: {
      'dry-run': { type: 'boolean', short: 'n', desc: 'Show what would be imported' },
      force: { type: 'boolean', desc: 'Overwrite tasks that already exist' },
    },
    max: 1, run: cmd.importOld,
  },
  {
    group: 'Setup',
    name: 'completion', aliases: [], args: '[zsh|bash]',
    summary: 'Print a shell completion script',
    max: 1, run: (ctx) => cmd.completion(ctx, COMMANDS), noDb: true, readOnly: true,
    examples: ['echo \'source <(tmr completion zsh)\' >> ~/.zshrc'],
  },
  { name: '_complete', aliases: [], args: '', summary: '', hidden: true, readOnly: true, run: (ctx) => cmd.complete(ctx, COMMANDS) },
];

const findCommand = (word) => COMMANDS.find((cm) => cm.name === word || cm.aliases.includes(word));

function mainHelp() {
  const visible = COMMANDS.filter((cm) => !cm.hidden);
  const label = (cm) => [cm.name, [...cm.aliases].sort((a, b) => a.length - b.length)[0]].filter(Boolean).join(', ');
  const w = Math.max(...visible.map((cm) => label(cm).length));
  const max = termWidth() || 100;
  const out = [
    `${c.bold('tmr')} ${c.dim(`v${pkg.version}`)} — time tracker for the terminal`,
    `${c.bold('Usage:')} tmr <command> [options]   ${c.dim('no command = status · tmr help <command> for details')}`,
  ];
  for (const group of ['Tracking', 'Reports', 'Planning', 'Editing', 'Setup']) {
    out.push('', c.bold(group));
    for (const cm of visible.filter((x) => x.group === group)) out.push(clip(`  ${pad(c.cyan(label(cm)), w)}  ${cm.summary}`, max));
  }
  out.push(
    '',
    c.dim('Tasks: a name (any case, quote spaces) or an id like t3 · +tag filters by tag · -h on any command'),
    c.dim(`Statuses: ${c.green('● running')} ${c.yellow('‖ paused')} ${c.gray('○ idle')} ${c.blue('✔ finished')} · --no-color or NO_COLOR · -V version`),
  );
  return out.flatMap((l) => wrapText(l, max)).join('\n');
}

function optionFlag(nameKey, o) {
  return (o.short ? `-${o.short}, ` : '    ') + `--${nameKey}` + (o.arg ? ` ${o.arg}` : '');
}

function commandHelp(cm) {
  const opts = Object.entries(cm.options ?? {});
  const out = [`${c.bold('Usage:')} tmr ${cm.name}${cm.args ? ' ' + cm.args : ''}${opts.length ? ' [options]' : ''}`, '', `  ${cm.summary}`];
  if (cm.aliases.length) out.push('', `${c.bold('Aliases:')} ${cm.aliases.join(', ')}`);
  if (opts.length) {
    const w = Math.max(...opts.map(([k, o]) => optionFlag(k, o).length));
    out.push('', c.bold('Options'));
    for (const [k, o] of opts) out.push(`  ${pad(optionFlag(k, o), w)}  ${o.desc}`);
  }
  if (cm.examples?.length) {
    out.push('', c.bold('Examples'));
    for (const ex of cm.examples) out.push(`  ${c.dim('$')} ${ex}`);
  }
  return out.flatMap((l) => wrapText(l, termWidth())).join('\n');
}

function suggest(word) {
  const dist = (a, b) => {
    const d = Array.from({ length: a.length + 1 }, (_, i) => [i, ...Array(b.length).fill(0)]);
    for (let j = 1; j <= b.length; j++) d[0][j] = j;
    for (let i = 1; i <= a.length; i++)
      for (let j = 1; j <= b.length; j++)
        d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1, d[i - 1][j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
    return d[a.length][b.length];
  };
  const names = COMMANDS.filter((cm) => !cm.hidden).flatMap((cm) => [cm.name, ...cm.aliases]);
  const best = names.map((n) => [n, dist(word, n)]).sort((a, b) => a[1] - b[1])[0];
  return best && best[1] <= 2 ? best[0] : null;
}

/** The command as typed, for the undo history: tmr start "Big Task" --at 9:00 */
function commandLine(argv) {
  const quote = (a) => (/^[\w@%+=:,./-]+$/.test(a) ? a : `"${a.replace(/(["\\$`])/g, '\\$1')}"`);
  return ['tmr', ...argv.map(quote)].join(' ');
}

export async function main(argv) {
  // Global color flags can appear anywhere.
  let colorFlag;
  argv = argv.filter((a) => {
    if (a === '--no-color') return !(colorFlag = 'never');
    if (a === '--color') return !(colorFlag = 'always');
    return true;
  });

  let db;
  const loadDb = () => (db ??= load());

  try {
    setColor(colorFlag ?? 'auto');
    const [first, ...rest] = argv;

    if (first === '-V' || first === '--version') return console.log(pkg.version);
    if (first === '-h' || first === '--help') return console.log(mainHelp());
    if (first === 'help') {
      const target = rest[0] && findCommand(rest[0]);
      return console.log(target ? commandHelp(target) : mainHelp());
    }

    const command = first === undefined ? findCommand('status') : findCommand(first);
    if (!command) {
      const s = suggest(first);
      throw new InputError(`Unknown command "${first}".${s ? ` Did you mean ${c.cyan(s)}?` : ''} See: tmr --help`);
    }

    /** @type {import('node:util').ParseArgsOptionsConfig} */
    const options = { help: { type: 'boolean', short: 'h' } };
    for (const [k, o] of Object.entries(command.options ?? {})) options[k] = { type: /** @type {"string" | "boolean"} */ (o.type), ...(o.short ? { short: o.short } : {}) };
    let parsed;
    try {
      parsed = parseArgs({ args: first === undefined ? [] : rest, options, allowPositionals: true, strict: true });
    } catch (err) {
      throw new InputError(`${err.message.replace(/\. To specify.*$/s, '')}\n\n${commandHelp(command)}`);
    }
    if (parsed.values.help) return console.log(commandHelp(command));

    const n = parsed.positionals.length;
    if (command.min && n < command.min) throw new InputError(`Missing arguments.\n\n${commandHelp(command)}`);
    if (command.max != null && n > command.max) {
      throw new InputError(`Too many arguments (quote names with spaces: "My Task").\n\n${commandHelp(command)}`);
    }

    const execute = async () => {
      if (!command.noDb) {
        loadDb();
        if (!colorFlag) setColor(db.config.color);
      }
      const ctx = { db, values: parsed.values, positionals: parsed.positionals, now: Date.now(), dirty: false };
      await command.run(ctx);
      if (ctx.dirty) save(db, { command: commandLine(argv) });
    };
    // Writers hold a lock for the whole read-modify-write so concurrent runs can't lose data.
    await (command.readOnly ? execute() : withLock(execute));
  } catch (err) {
    if (err instanceof TaskError || err instanceof InputError || err instanceof StoreError) {
      fail(err.message);
      process.exitCode = 1;
    } else {
      fail(err.stack ?? String(err));
      process.exitCode = 2;
      fail('This is a bug in tmr. Please report it with the message above.');
    }
  }
}
