import readline from 'node:readline/promises';

import * as T from '../tasks.js';
import { load, swapWithBackup } from '../store.js';
import { InputError, formatDate, formatTime, parseDuration } from '../time.js';
import { c, ok, statusIcon } from '../ui.js';
import { addTask, byStatus, findTask, name, parseStatuses, requireTask, select, short, taskKey, tid } from './shared.js';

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

export function undo(_ctx) {
  const when = swapWithBackup();
  const db = load();
  const n = Object.keys(db.tasks).length;
  ok(`${c.green('↶')} Restored the version saved at ${formatTime(when)} ${c.dim(`(${n} task${n === 1 ? '' : 's'})`)}`);
  ok(c.dim('  Run `tmr undo` again to redo.'));
}
