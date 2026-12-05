import * as T from '../tasks.js';
import { InputError, formatTime, parseAt } from '../time.js';
import { c, ok, statusIcon, truncate } from '../ui.js';
import { addTags, addTask, applyPlanOptions, byStatus, clockOrDate, findTask, forgotten, forgottenLines, implicitRunning, name, requireTask, short, showPlan, similarNames, splitTags, tagText, taskKey, tid } from './shared.js';

// ───────────────────────── tracking ─────────────────────────

function pauseOthers(ctx, except, at) {
  for (const other of byStatus(ctx.db, ctx.now, T.RUNNING)) {
    if (other === except) continue;
    const s = T.openSession(other);
    T.pause(other, Math.max(at, new Date(s.start).getTime()), ctx.now);
    ctx.dirty = true;
    ok(`${statusIcon(T.PAUSED)} Paused   ${name(other)} ${c.dim(`· total ${short(T.totalMs(other, ctx.now))}`)}`);
  }
}

function atSuffix(ctx, at) {
  return ctx.values.at ? c.dim(` at ${clockOrDate(at, ctx)}`) : '';
}

export function start(ctx, opts) {
  const { positionals, values } = ctx;
  if (values.all) return startAll(ctx);
  if (!positionals.length) throw new InputError('Missing arguments: give a task name, or use --all to start every paused and idle task.\n\nUsage: tmr start <task> [description...]  |  tmr start --all');
  return startOne(ctx, opts);
}

/** Start every task that isn't running or finished: paused ones and idle ones (e.g. made with `tmr new`). */
function startAll(ctx) {
  const { db, now, positionals, values } = ctx;
  if (positionals.length) throw new InputError('Give a task or --all, not both');
  if (values.due || values.target || values.estimate) throw new InputError('--due and --target set one task: tmr start <task> --due <when>');
  if (values.exclusive) throw new InputError('--all and --exclusive conflict: only one task can run with --exclusive');
  const targets = byStatus(db, now, T.PAUSED, T.IDLE).sort((a, b) => a.key.localeCompare(b.key));
  if (!targets.length) throw new T.TaskError('Nothing to start: every task is already running or finished');
  if (db.config.exclusive && targets.length + byStatus(db, now, T.RUNNING).length > 1) {
    throw new T.TaskError('Exclusive mode is on, so only one task can run at a time. Start one: tmr start <task>\n  (or turn it off: tmr config exclusive false)');
  }
  for (const task of targets) {
    ctx.positionals = [task.key];
    startOne(ctx);
  }
}

function startOne(ctx, { exclusive = false } = {}) {
  const { db, now, positionals, values } = ctx;
  let task = findTask(db, positionals[0]); // by id (t3) or name
  const key = task ? task.key : taskKey(positionals[0]);
  const { tags, description } = splitTags(positionals.slice(1));
  const at = values.at ? parseAt(values.at, now, { fmt: db.config.dateFormat }) : now;

  if (task && T.statusOf(task) === T.RUNNING) {
    if (exclusive || values.exclusive) pauseOthers(ctx, task, at);
    if (description) task.description = description;
    const added = addTags(task, tags);
    applyPlanOptions(ctx, task);
    ctx.dirty = Boolean(description || added.length || values.due || values.target || values.estimate) || ctx.dirty;
    ok(`${statusIcon(T.RUNNING)} ${name(task)} is already running ${c.dim(`· session ${short(T.sessionMs(T.openSession(task), now))} · total ${short(T.totalMs(task, now))}`)}`);
    return;
  }

  if (exclusive || values.exclusive || db.config.exclusive) pauseOthers(ctx, task, at);

  const created = !task;
  let typoHint = '';
  if (created) {
    const close = similarNames(key, Object.values(db.tasks).map((t) => t.key), { max: 1 });
    task = addTask(db, T.createTask(key, at));
    if (close.length) {
      const other = findTask(db, close[0]);
      typoHint = c.dim(`  New task "${key}". Meant ${other.key} (${tid(other)})? Undo with: tmr undo, then tmr start ${tid(other)}`);
    }
  }
  const { before } = T.start(task, at, now);
  if (description) task.description = description;
  addTags(task, tags);
  applyPlanOptions(ctx, task);

  const verb = created || before === T.IDLE ? 'Started ' : before === T.FINISHED ? 'Reopened' : 'Resumed ';
  const extra = created || before === T.IDLE ? '' : c.dim(` · total so far ${short(T.totalMs(task, now))}`);
  ok(`${statusIcon(T.RUNNING)} ${c.green(verb)} ${name(task)}${tags.length ? ` ${tagText(task)}` : ''}${atSuffix(ctx, at)}${extra}`);
  if (typoHint) console.error(typoHint);
  if (values.due || values.target || values.estimate) showPlan(ctx, task);
  ctx.dirty = true;
  for (const line of forgottenLines(ctx).filter((_, i) => forgotten(ctx)[i].task !== task)) console.error(`  ${line}`);
}

/** Create a task without starting it (it stays idle until `tmr start`). */
export function create(ctx) {
  const { db, now, positionals } = ctx;
  const existing = findTask(db, positionals[0]);
  if (existing) {
    throw new T.TaskError(`"${existing.key}" already exists (${T.statusOf(existing)}). Start it with: tmr start "${existing.key}"`);
  }
  const key = taskKey(positionals[0]);
  const { tags, description } = splitTags(positionals.slice(1));
  const task = T.createTask(key, now);
  task.description = description;
  addTags(task, tags);
  applyPlanOptions(ctx, task); // before adding, so a bad --due leaves nothing behind
  addTask(db, task);
  ok(`${statusIcon(T.IDLE)} ${c.green('Created ')} ${name(task)}${task.tags.length ? ` ${tagText(task)}` : ''}${description ? c.dim(` · ${truncate(description, 40)}`) : ''} ${c.dim(`· start it with: tmr start "${key}"`)}`);
  if (task.due || task.estimate) showPlan(ctx, task);
  ctx.dirty = true;
}

export function switchTo(ctx) {
  return start(ctx, { exclusive: true });
}

export function pause(ctx) {
  const { db, now, positionals, values } = ctx;
  const at = values.at ? parseAt(values.at, now, { fmt: db.config.dateFormat }) : now;
  let targets;
  if (positionals[0]) targets = [requireTask(db, positionals[0])];
  else {
    targets = byStatus(db, now, T.RUNNING);
    if (!targets.length) throw new T.TaskError('Nothing is running');
  }
  for (const task of targets) {
    const s = T.pause(task, at, now);
    ok(
      `${statusIcon(T.PAUSED)} ${c.yellow('Paused  ')} ${name(task)}${atSuffix(ctx, at)} ${c.dim(`· session ${short(T.sessionMs(s, now))} · total ${short(T.totalMs(task, now))}`)}`,
    );
  }
  ctx.dirty = true;
}

export function resume(ctx) {
  const { db, now, positionals, values } = ctx;
  if (values.all) {
    if (positionals[0]) throw new InputError('Give a task or --all, not both');
    return resumeGroup(ctx);
  }
  let task;
  if (positionals[0]) {
    task = requireTask(db, positionals[0]);
    const st = T.statusOf(task);
    if (st === T.RUNNING) throw new T.TaskError(`"${task.key}" is already running`);
  } else {
    // most recently paused task
    task = byStatus(db, now, T.PAUSED).sort((a, b) => T.lastActivity(b, now) - T.lastActivity(a, now))[0];
    if (!task) throw new T.TaskError('No paused task to resume');
  }
  ctx.positionals = [task.key];
  return startOne(ctx);
}

/** Resume every task paused together in the last pause (e.g. by `tmr pause`). */
function resumeGroup(ctx) {
  const { db, now } = ctx;
  const paused = byStatus(db, now, T.PAUSED);
  if (!paused.length) throw new T.TaskError('No paused task to resume');
  const ended = (t) => new Date(t.sessions.at(-1).end).getTime();
  const last = Math.max(...paused.map(ended));
  const group = paused.filter((t) => last - ended(t) < 1000).sort((a, b) => a.key.localeCompare(b.key));
  if (group.length > 1 && db.config.exclusive) {
    throw new T.TaskError(`Exclusive mode is on, so only one task can run at a time. Resume one: tmr up <task>\n  (or turn it off: tmr config exclusive false)`);
  }
  for (const task of group) {
    ctx.positionals = [task.key];
    startOne(ctx);
  }
}

export function finish(ctx) {
  const { db, now, positionals, values } = ctx;
  const [key, ...rest] = positionals;
  const task = key ? requireTask(db, key) : implicitRunning(db, now, 'finish');
  const at = values.at ? parseAt(values.at, now, { fmt: db.config.dateFormat }) : now;
  T.finish(task, at, now);
  const description = rest.join(' ').trim();
  if (description) task.description = description;
  ok(`${statusIcon(T.FINISHED)} ${c.blue('Finished')} ${name(task)}${atSuffix(ctx, at)} ${c.dim(`· total ${short(T.totalMs(task, now))}`)}`);
  ctx.dirty = true;
}

export function cancel(ctx) {
  const { db, now, positionals } = ctx;
  const task = positionals[0] ? requireTask(db, positionals[0]) : implicitRunning(db, now, 'cancel');
  const s = T.cancel(task);
  const removedTask = !task.sessions.length && !task.adjustments.length && !task.description;
  if (removedTask) delete db.tasks[task.key];
  ok(
    `${c.red('✖')} Discarded the running session of ${name(task)} ${c.dim(`(${short(T.sessionMs(s, now))} since ${formatTime(new Date(s.start).getTime())})`)}` +
      (removedTask ? c.dim(' · task removed, it had no other time') : ''),
  );
  ctx.dirty = true;
}
