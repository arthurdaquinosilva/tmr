import readline from 'node:readline/promises';

import * as T from '../tasks.js';
import { HISTORY_SIZE, load, readHistory, travel } from '../store.js';
import { InputError, formatDate, formatTime, parseDuration } from '../time.js';
import { c, clip, ok, pad, statusIcon, termWidth } from '../ui.js';
import { addTask, byStatus, findTask, name, parseStatuses, requireTask, select, short, taskKey, tid } from './shared.js';
import { addTags, hasTag, parseTag, tagText } from './shared.js';
import { renderByTag } from './reports.js';

// ───────────────────────── editing ─────────────────────────

export function describe(ctx) {
  const { db, positionals } = ctx;
  const [key, ...rest] = positionals;
  const task = requireTask(db, key);
  const text = rest.join(' ').trim();
  if (!text && !ctx.values.clear) {
    ok(task.description ? task.description : c.dim(`"${task.key}" has no description`));
    return;
  }
  task.description = ctx.values.clear ? '' : text;
  ok(`${c.green('✔')} ${ctx.values.clear ? 'Cleared description of' : 'Updated description of'} ${name(task)}`);
  ctx.dirty = true;
}

/** Show, add or remove a task's tags; with no task, list every tag and its time. */
export function tag(ctx) {
  const { db, positionals, values } = ctx;
  if (!positionals.length) {
    if (values.remove || values.clear) throw new InputError('Say which task: tmr tag <task> --remove <tag>');
    return void ok(renderByTag(ctx));
  }
  const [key, ...words] = positionals;
  const task = requireTask(db, key);
  const tags = words.flatMap((w) => w.split(/[\s,]+/)).filter(Boolean).map(parseTag);
  if (values.clear) {
    if (tags.length) throw new InputError('Give tags or --clear, not both');
    if (!task.tags.length) return void ok(c.dim(`${task.key} has no tags`));
    const old = tagText(task);
    task.tags = [];
    ctx.dirty = true;
    return void ok(`${c.green('✔')} Removed ${old} from ${name(task)}`);
  }
  if (!tags.length) {
    if (values.remove) throw new InputError('Which tags? tmr tag <task> --remove clientA');
    return void ok(task.tags.length ? tagText(task) : c.dim(`${task.key} has no tags. Add some: tmr tag ${tid(task)} clientA billable`));
  }
  if (values.remove) {
    const missing = tags.filter((g) => !hasTag(task, g));
    if (missing.length === tags.length) throw new T.TaskError(`${task.key} doesn't have ${missing.map((g) => `+${g}`).join(' ')}`);
    task.tags = task.tags.filter((g) => !tags.some((x) => x.toLowerCase() === g.toLowerCase()));
    ctx.dirty = true;
    ok(`${c.green('✔')} Removed ${tags.filter((g) => !missing.includes(g)).map((g) => `+${g}`).join(' ')} from ${name(task)}${task.tags.length ? c.dim(` · now ${tagText(task, { plain: true })}`) : ''}`);
    return;
  }
  const added = addTags(task, tags);
  if (!added.length) return void ok(c.dim(`${task.key} already has ${tags.map((g) => `+${g}`).join(' ')}`));
  ctx.dirty = true;
  ok(`${c.green('✔')} Tagged ${name(task)} ${tagText(task)}`);
}

export function rename(ctx) {
  const { db, positionals } = ctx;
  const [from, ...rest] = positionals;
  const task = requireTask(db, from);
  const to = taskKey(rest.join(' '));
  const clash = findTask(db, to);
  if (clash && clash !== task) throw new T.TaskError(`A task named "${clash.key}" already exists`);
  delete db.tasks[task.key];
  const old = task.key;
  task.key = to;
  db.tasks[to] = task;
  ok(`${c.green('✔')} Renamed ${c.dim(old)} → ${name(task)}`);
  ctx.dirty = true;
}

function adjustCmd(ctx, sign) {
  const { db, now, positionals, values } = ctx;
  if (values.all) return adjustAll(ctx, sign);
  if (values.status) throw new InputError('--status only works together with --all');
  if (positionals.length < 2) {
    throw new InputError(`Missing arguments. Use: tmr ${sign > 0 ? 'add' : 'sub'} <task> <time> [note], or tmr ${sign > 0 ? 'add' : 'sub'} --all <time> [note]`);
  }
  const [rawKey, time, ...note] = positionals;
  const delta = parseDuration(time) * sign;
  if (delta === 0) throw new InputError('Duration must be greater than zero');
  let task = findTask(db, rawKey); // by id (t3) or name
  if (!task) {
    if (sign < 0) requireTask(db, rawKey);
    task = addTask(db, T.createTask(taskKey(rawKey), now));
  }
  T.adjust(task, delta, note.join(' ').trim(), now);
  const verb = sign > 0 ? c.green(`Added ${short(Math.abs(delta))} to`) : c.yellow(`Subtracted ${short(-delta)} from`);
  ok(`${c.green('✔')} ${verb} ${name(task)} ${c.dim(`· total ${short(T.totalMs(task, now))}`)}`);
  ctx.dirty = true;
}

/** Add or subtract the same time on many tasks: every unfinished task, or the statuses in --status. */
function adjustAll(ctx, sign) {
  const { db, now, positionals, values } = ctx;
  const verbWord = sign > 0 ? 'add' : 'sub';
  const [time, ...note] = positionals;
  if (!time) throw new InputError(`Missing time. Use: tmr ${verbWord} --all <time> [note]`);
  let delta;
  try {
    delta = parseDuration(time) * sign;
  } catch {
    throw new InputError(`"${time}" is not a time. With --all, don't name a task: tmr ${verbWord} --all <time> [note]`);
  }
  if (delta === 0) throw new InputError('Duration must be greater than zero');
  const statuses = parseStatuses(values.status) ?? [T.RUNNING, T.PAUSED, T.IDLE];
  const targets = byStatus(db, now, ...statuses).sort((a, b) => a.id - b.id);
  if (!targets.length) {
    throw new T.TaskError(values.status ? `No ${statuses.join('/')} tasks` : 'No unfinished tasks. To include finished ones: -s finished');
  }
  // All or nothing: check every task before changing any.
  const short_ = targets.filter((t) => T.totalMs(t, now) + delta < 0);
  if (short_.length) {
    const list = short_.map((t) => `${t.key} (${tid(t)}) has ${short(T.totalMs(t, now))}`).join(', ');
    throw new T.TaskError(`Can't subtract ${short(-delta)}: ${list}. Nothing was changed.`);
  }
  for (const task of targets) {
    T.adjust(task, delta, note.join(' ').trim(), now);
    const verb = sign > 0 ? c.green(`Added ${short(delta)} to`) : c.yellow(`Subtracted ${short(-delta)} from`);
    ok(`${c.green('✔')} ${verb} ${name(task)} ${c.dim(`· total ${short(T.totalMs(task, now))}`)}`);
  }
  ok(c.dim(`${targets.length} task${targets.length === 1 ? '' : 's'} changed · tmr undo reverts all of them`));
  ctx.dirty = true;
}

export const add = (ctx) => adjustCmd(ctx, 1);
export const subtract = (ctx) => adjustCmd(ctx, -1);

async function confirm(question) {
  if (!process.stdin.isTTY) throw new InputError('Refusing to delete without confirmation in a non-interactive shell. Pass --yes.');
  const rl = readline.createInterface({ input: process.stdin, output: process.stdout });
  try {
    return /^y(es)?$/i.test((await rl.question(question)).trim());
  } finally {
    rl.close();
  }
}

export async function remove(ctx) {
  const { db, positionals, values } = ctx;
  const pattern = positionals[0];
  const hasRange = ['today', 'week', 'month', 'last', 'since', 'until'].some((k) => values[k]);
  if (!pattern && !values.all && !values.status && !hasRange) {
    throw new InputError('Say what to delete: a task name/pattern, --status <s>, a range (--today, --last 1h, --since …) or --all');
  }
  // An exact name deletes just that task, even if it's a substring of others.
  const exact = pattern && !hasRange && !values.status && findTask(db, pattern);
  const tasks = exact ? [exact] : select(ctx, values.all ? null : pattern, { byStart: true }).tasks;
  if (!tasks.length) throw new T.TaskError('No tasks match');

  const cfg = db.config;
  const started = (t) => T.firstActivity(t);
  const preview = tasks.slice(0, 8).map(
    (t) => `  ${statusIcon(T.statusOf(t))} ${c.dim(tid(t))} ${t.key} ${c.dim(`${short(T.totalMs(t, ctx.now))} · started ${formatDate(started(t), cfg.dateFormat)} ${formatTime(started(t))}`)}`,
  );
  if (tasks.length > 8) preview.push(c.dim(`  … and ${tasks.length - 8} more`));
  if (!values.yes) {
    ok(preview.join('\n'));
    if (!(await confirm(`Delete ${tasks.length} task${tasks.length === 1 ? '' : 's'}? [y/N] `))) {
      ok(c.dim('Nothing deleted.'));
      return;
    }
  }
  for (const t of tasks) delete db.tasks[t.key];
  ok(`${c.red('✖')} Deleted ${tasks.length} task${tasks.length === 1 ? '' : 's'} ${c.dim('· tmr undo brings them back')}`);
  ctx.dirty = true;
}

function steps(ctx) {
  const n = ctx.positionals[0] ?? '1';
  if (!/^\d+$/.test(n) || Number(n) < 1) throw new InputError(`"${n}" is not a number of changes. Use: tmr undo 3`);
  return Number(n);
}

function reportTravel(direction, done) {
  const db = load();
  const n = Object.keys(db.tasks).length;
  const verb = direction === 'undo' ? `${c.green('↶')} Undid` : `${c.green('↷')} Redid`;
  for (const e of done) {
    ok(`${verb} ${e.command ? c.bold(e.command) : 'the last change'} ${c.dim(`· made ${formatDate(e.at, db.config.dateFormat)} ${formatTime(e.at)}`)}`);
  }
  const h = readHistory();
  const next = direction === 'undo' ? `tmr redo${done.length > 1 ? ` ${done.length}` : ''} reverts it` : `${h.redo.length} more to redo`;
  ok(c.dim(`  ${n} task${n === 1 ? '' : 's'} now · ${next}`));
}

export function undo(ctx) {
  reportTravel('undo', travel('undo', steps(ctx)));
}

export function redo(ctx) {
  reportTravel('redo', travel('redo', steps(ctx)));
}

/** List the undo and redo stacks, newest first. */
export function history(ctx) {
  const h = readHistory();
  const cfg = (() => {
    try {
      return load().config;
    } catch {
      return { dateFormat: 'dd/mm' };
    }
  })();
  if (ctx.values.json) {
    const row = ({ at, command }) => ({ at: new Date(at).toISOString(), command });
    process.stdout.write(JSON.stringify({ undo: h.undo.toReversed().map(row), redo: h.redo.toReversed().map(row) }, null, 2) + '\n');
    return;
  }
  if (!h.undo.length && !h.redo.length) return void ok(c.dim('No changes yet. Every change you make can be undone with tmr undo.'));
  const when = (at) => `${formatDate(at, cfg.dateFormat)} ${formatTime(at)}`;
  if (h.redo.length) {
    ok(c.bold('Redo') + c.dim(' (tmr redo [n])'));
    h.redo.forEach((e, i) => ok(clip(`  ${c.dim(pad(String(h.redo.length - i), 3, 'right'))}  ${c.dim(when(e.at))}  ${c.dim(e.command || '(unknown)')}`, termWidth())));
    ok('');
  }
  ok(c.bold('Undo') + c.dim(` (tmr undo [n], newest first, up to ${HISTORY_SIZE})`));
  if (!h.undo.length) ok(c.dim('  nothing'));
  h.undo.toReversed().forEach((e, i) => ok(clip(`  ${c.dim(pad(String(i + 1), 3, 'right'))}  ${c.dim(when(e.at))}  ${e.command || c.dim('(unknown)')}`, termWidth())));
}
