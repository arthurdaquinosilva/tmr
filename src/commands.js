import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import readline from 'node:readline/promises';

import * as T from './tasks.js';
import { DEFAULT_CONFIG, assignIds, dbPath, load, swapWithBackup } from './store.js';
import {
  InputError,
  formatAgo,
  formatClock,
  formatDate,
  formatDuration,
  formatSpan,
  formatTime,
  parseAt,
  parseBound,
  parseDay,
  parseDue,
  parseDuration,
  parseWorkHours,
  roundUp,
  startOfDay,
  workTime,
} from './time.js';
import { SEPARATOR, c, clip, flow, ok, pad, statusBadge, statusIcon, table, termWidth, truncate, warn, width, wrapText } from './ui.js';

const dur = (ms) => formatDuration(ms);

/** The threshold setting in ms (0 = off): the hours every task should get. */
const thresholdMs = (cfg) => (cfg.threshold ? parseDuration(cfg.threshold) : 0);
/** The hours this task should get: its own target, else the threshold (null = none). */
const targetMs = (task, cfg) => task?.estimate ?? (thresholdMs(cfg) || null);
const isOver = (ms, cfg, task = null) => {
  const limit = targetMs(task, cfg);
  return limit > 0 && ms >= limit;
};

/**
 * A duration as shown in a view: flagged with ⚑ when it reaches the task's target
 * (and red when color is on, so the flag also survives copy/paste), otherwise
 * green while running.
 */
function durShown(ms, cfg, { running = false, task = null } = {}) {
  const text = dur(ms);
  if (isOver(ms, cfg, task)) return c.red(`${text} ⚑`);
  return running ? c.green(text) : text;
}
const short = (ms) => formatDuration(ms, { compact: true });
/** "t3": the short id you can type instead of a task's name. */
export const tid = (task) => `t${task.id}`;
const ID_RE = /^t(\d+)$/i;
const name = (task) => `${c.bold(task.key)} ${c.dim(`(${tid(task)})`)}`;

/** Put a new task in the db and give it the next id. */
function addTask(db, task) {
  db.tasks[task.key] = task;
  assignIds(db);
  return task;
}

// ───────────────────────── task lookup ─────────────────────────

/** Validate a task name typed by the user. */
function taskKey(raw) {
  const key = String(raw ?? '').trim().replace(/\s+/g, ' ');
  if (!key) throw new InputError('Task name cannot be empty');
  if (ID_RE.test(key)) throw new InputError(`No task has the id "${key}". Names like t1 are reserved for task ids.`);
  if (key.length > 200) throw new InputError('Task name is too long (max 200 characters)');
  if (/[\u0000-\u001f\u007f]/.test(key)) throw new InputError('Task name cannot contain control characters');
  return key;
}

/** Find a task by id (t3) or by name, ignoring case. */
function findTask(db, rawKey) {
  const key = String(rawKey ?? '').trim().replace(/\s+/g, ' ');
  const id = key.match(ID_RE);
  if (id) {
    const byId = Object.values(db.tasks).find((t) => t.id === Number(id[1]));
    if (byId) return byId;
  }
  if (db.tasks[key]) return db.tasks[key];
  const lower = key.toLowerCase();
  return Object.values(db.tasks).find((t) => t.key.toLowerCase() === lower) ?? null;
}

function requireTask(db, rawKey) {
  const task = findTask(db, rawKey);
  if (task) return task;
  const key = taskKey(rawKey);
  const lower = key.toLowerCase();
  const similar = Object.keys(db.tasks).filter((k) => k.toLowerCase().includes(lower) || lower.includes(k.toLowerCase()));
  const hint = similar.length ? ` Did you mean ${similar.map((s) => `"${s}"`).join(', ')}?` : '';
  throw new T.TaskError(`No task named "${key}".${hint}`);
}

function byStatus(db, now, ...statuses) {
  return Object.values(db.tasks).filter((t) => statuses.includes(T.statusOf(t)));
}

/** When the task is omitted, use the single running task. */
function implicitRunning(db, now, verb) {
  const running = byStatus(db, now, T.RUNNING);
  if (running.length === 1) return running[0];
  if (!running.length) throw new T.TaskError(`Nothing is running. Tell me which task to ${verb}: tmr ${verb} <task>`);
  throw new T.TaskError(
    `${running.length} tasks are running (${running.map((t) => `"${t.key}"`).join(', ')}). Tell me which one: tmr ${verb} <task>`,
  );
}

function matcher(pattern) {
  if (!pattern || pattern === 'all') return () => true;
  const id = pattern.match(ID_RE);
  if (id) return (t) => t.id === Number(id[1]);
  if (pattern.includes('*')) {
    const re = new RegExp('^' + pattern.split('*').map((p) => p.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('.*') + '$', 'i');
    return (t) => re.test(t.key);
  }
  const lower = pattern.toLowerCase();
  return (t) => t.key.toLowerCase().includes(lower);
}

function parseStatuses(list) {
  if (!list) return null;
  const out = list.split(',').map((s) => s.trim().toLowerCase()).filter(Boolean);
  for (const s of out) {
    if (!T.STATUSES.includes(s)) throw new InputError(`Unknown status "${s}". Use: ${T.STATUSES.join(', ')}`);
  }
  return out;
}

function parseRange(values, now, cfg) {
  const kinds = [values.today && '--today', values.week && '--week', values.month && '--month', values.last && '--last', (values.since || values.until) && '--since/--until'].filter(Boolean);
  if (kinds.length > 1) throw new InputError(`Use only one of ${kinds.join(', ')}`);
  if (values.today) return { from: startOfDay(now), to: null, label: 'today' };
  if (values.week) return { from: parseDay('week', now), to: null, label: 'this week' };
  if (values.month) return { from: parseDay('month', now), to: null, label: 'this month' };
  if (values.last) return { from: now - parseDuration(values.last), to: null, label: `last ${values.last}` };
  if (!values.since && !values.until) return null;
  const since = values.since ? parseBound(values.since, now, cfg.dateFormat) : null;
  const until = values.until ? parseBound(values.until, now, cfg.dateFormat) : null;
  const from = since ? since.t : null;
  const to = until ? (until.exact ? until.t : until.t + 86_400_000) : null;
  if (from != null && to != null && to <= from) throw new InputError('--until must be after --since');
  const show = (b, t) => formatDate(t, cfg.dateFormat) + (b.exact ? ` ${formatTime(t)}` : '');
  const label = [since && `since ${show(since, from)}`, until && `until ${show(until, until.exact ? to : to - 1)}`].filter(Boolean).join(' ');
  return { from, to, label };
}

const STATUS_ORDER = { running: 0, paused: 1, idle: 2, finished: 3 };

/** Shared by report / export / delete. */
function select(ctx, pattern, { byStart = false } = {}) {
  const { db, values, now } = ctx;
  const statuses = parseStatuses(values.status);
  const range = parseRange(values, now, db.config);
  const match = matcher(pattern);
  // Reports want tasks with time inside the range; delete wants tasks that *started* in it,
  // so an old task you happened to work on today is never caught by `rm --today`.
  const inRange = byStart ? (t) => T.startedIn(t, range) : (t) => T.activeIn(t, now, range);
  const tasks = Object.values(db.tasks).filter(
    (t) => match(t) && (!statuses || statuses.includes(T.statusOf(t))) && inRange(t),
  );

  const sort = values.sort ?? 'status';
  const cmp = {
    status: (a, b) => STATUS_ORDER[T.statusOf(a)] - STATUS_ORDER[T.statusOf(b)] || T.lastActivity(b, now) - T.lastActivity(a, now),
    recent: (a, b) => T.lastActivity(b, now) - T.lastActivity(a, now),
    name: (a, b) => a.key.localeCompare(b.key),
    time: (a, b) => T.totalMs(b, now, range) - T.totalMs(a, now, range),
  }[sort];
  if (!cmp) throw new InputError(`Unknown sort "${sort}". Use: status, recent, name, time`);
  tasks.sort(cmp);
  return { tasks, range, statuses };
}

function statusCounts(tasks) {
  const counts = {};
  for (const t of tasks) counts[T.statusOf(t)] = (counts[T.statusOf(t)] ?? 0) + 1;
  return T.STATUSES.filter((s) => counts[s]).map((s) => `${statusIcon(s)} ${counts[s]} ${s}`);
}

function money(amount, cfg) {
  return `${cfg.currency}${amount.toFixed(2)}`;
}

// ───────────────────────── deadlines ─────────────────────────

/** Deadline forecast for every task (see T.forecast), counting only work hours if set. */
function plan(ctx) {
  const { db, now } = ctx;
  return T.forecast(Object.values(db.tasks), now, (a, b) => workTime(a, b, db.config.workHours), (t) => targetMs(t, db.config));
}

const hasPlan = (t, cfg) => Boolean(t.due || targetMs(t, cfg));

/** What is still missing to reach the task's target: "2h 50m", "✔ reached", or — without a target. */
function missingText(task, ctx, { plain = false } = {}) {
  const goal = targetMs(task, ctx.db.config);
  if (!goal) return plain ? '—' : c.dim('—');
  const left = goal - T.totalMs(task, ctx.now);
  const own = task.estimate && task.estimate !== thresholdMs(ctx.db.config) ? ` of ${formatSpan(goal).replace(/ 00[hm]$/, '')}` : '';
  if (left <= 0) return plain ? `✔ reached${own}` : c.green('✔ reached') + c.dim(own);
  return plain ? `${short(left)}${own}` : short(left) + c.dim(own);
}

/** The verdict: "✔ fits", "⚑ won't fit (1h short)", "⚑ won't fit: tasks due first need 6h", "⚑ overdue 2h"… */
function forecastText(f, { plain = false } = {}) {
  const paint = (fn, s) => (plain ? s : fn(s));
  switch (f.state) {
    case 'on-track':
      return paint(c.green, '✔ fits');
    case 'open':
      return paint(c.dim, 'no target');
    case 'at-risk':
      // It would fit on its own: the tasks due before it are what take the time.
      if (f.before > 0 && f.available - (f.remaining ?? 0) >= 0) {
        return paint(c.red, `⚑ won't fit: tasks due first need ${formatSpan(f.before)}`);
      }
      return paint(c.red, `⚑ won't fit (${formatSpan(-f.slack)} short)`);
    case 'overdue':
      return paint(c.red, `⚑ overdue ${formatSpan(-f.left)}`);
    case 'on-time':
      return paint(c.blue, 'done on time');
    case 'late':
      return paint(c.yellow, `done ${formatSpan(f.late)} late`);
    case 'no-due':
      return f.remaining ? `${short(f.remaining)} missing` : paint(c.green, '✔ target reached');
    default:
      return '';
  }
}

/** Time left before the deadline (working time when workHours is set); — when finished or none. */
function leftText(f, { plain = false } = {}) {
  if (!f || f.available == null || f.state === 'overdue') return plain ? '—' : c.dim('—');
  return formatSpan(f.available);
}

/** One line with the numbers behind a verdict: "9h 00m missing · 20h 00m left · ✔ fits". */
function planSummary(f) {
  const parts = [];
  if (f.target != null && f.due != null && !['on-time', 'late'].includes(f.state)) {
    parts.push(f.remaining ? `${short(f.remaining)} missing` : 'target reached');
  }
  if (f.available != null && f.state !== 'overdue') parts.push(`${formatSpan(f.available)} left`);
  const verdict = forecastText(f);
  return parts.length ? `${c.dim(parts.join(' · ') + ' ·')} ${verdict}` : verdict;
}

/** The ⚑ note for footers: how many unfinished tasks will miss (or missed) their deadline. */
function behindNote(forecasts) {
  const n = [...forecasts.values()].filter((f) => T.BEHIND.includes(f.state)).length;
  return n ? `⚑ ${n} deadline${n === 1 ? '' : 's'} at risk` : '';
}

function planNotes(forecasts, cfg) {
  const behind = behindNote(forecasts);
  return [behind && c.red(behind), cfg.workHours && c.dim(`Left counts ${cfg.workHours} each day`)].filter(Boolean);
}

/** Apply --due / --estimate given to new or start. */
function applyPlanOptions(ctx, task) {
  const { values, now, db } = ctx;
  if (values.due) task.due = new Date(parseDue(values.due, now, db.config.dateFormat)).toISOString();
  const goal = values.target ?? values.estimate;
  if (goal) task.estimate = parseEstimate(goal);
}

function parseEstimate(text) {
  const est = parseDuration(text);
  if (est <= 0) throw new InputError('The target must be greater than zero');
  return est;
}

function planLine(ctx, task) {
  const f = plan(ctx).get(task);
  const text = f && planSummary(f);
  return text ? `  ${c.dim('Forecast:')} ${text}` : '';
}

/** Print the forecast line when there is one. */
function showPlan(ctx, task) {
  const line = planLine(ctx, task);
  if (line) ok(line);
}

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
  return ctx.values.at ? c.dim(` at ${formatTime(at)}`) : '';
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
  const description = positionals.slice(1).join(' ').trim();
  const at = values.at ? parseAt(values.at, now) : now;

  if (task && T.statusOf(task) === T.RUNNING) {
    if (exclusive || values.exclusive) pauseOthers(ctx, task, at);
    if (description) task.description = description;
    applyPlanOptions(ctx, task);
    ctx.dirty = Boolean(description || values.due || values.target || values.estimate) || ctx.dirty;
    ok(`${statusIcon(T.RUNNING)} ${name(task)} is already running ${c.dim(`· session ${short(T.sessionMs(T.openSession(task), now))} · total ${short(T.totalMs(task, now))}`)}`);
    return;
  }

  if (exclusive || values.exclusive || db.config.exclusive) pauseOthers(ctx, task, at);

  const created = !task;
  if (created) {
    task = addTask(db, T.createTask(key, at));
  }
  const { before } = T.start(task, at, now);
  if (description) task.description = description;
  applyPlanOptions(ctx, task);

  const verb = created || before === T.IDLE ? 'Started ' : before === T.FINISHED ? 'Reopened' : 'Resumed ';
  const extra = created || before === T.IDLE ? '' : c.dim(` · total so far ${short(T.totalMs(task, now))}`);
  ok(`${statusIcon(T.RUNNING)} ${c.green(verb)} ${name(task)}${atSuffix(ctx, at)}${extra}`);
  if (values.due || values.target || values.estimate) showPlan(ctx, task);
  ctx.dirty = true;
}

/** Create a task without starting it (it stays idle until `tmr start`). */
export function create(ctx) {
  const { db, now, positionals } = ctx;
  const existing = findTask(db, positionals[0]);
  if (existing) {
    throw new T.TaskError(`"${existing.key}" already exists (${T.statusOf(existing)}). Start it with: tmr start "${existing.key}"`);
  }
  const key = taskKey(positionals[0]);
  const description = positionals.slice(1).join(' ').trim();
  const task = T.createTask(key, now);
  task.description = description;
  applyPlanOptions(ctx, task); // before adding, so a bad --due leaves nothing behind
  addTask(db, task);
  ok(`${statusIcon(T.IDLE)} ${c.green('Created ')} ${name(task)}${description ? c.dim(` · ${truncate(description, 40)}`) : ''} ${c.dim(`· start it with: tmr start "${key}"`)}`);
  if (task.due || task.estimate) showPlan(ctx, task);
  ctx.dirty = true;
}

export function switchTo(ctx) {
  return start(ctx, { exclusive: true });
}

export function pause(ctx) {
  const { db, now, positionals, values } = ctx;
  const at = values.at ? parseAt(values.at, now) : now;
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
  const at = values.at ? parseAt(values.at, now) : now;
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

// ───────────────────────── status ─────────────────────────

function statusTasks(ctx) {
  const { db, now, values } = ctx;
  const statuses = values.all ? T.STATUSES : [T.RUNNING, T.PAUSED];
  return Object.values(db.tasks)
    .filter((t) => statuses.includes(T.statusOf(t)))
    .sort((a, b) => STATUS_ORDER[T.statusOf(a)] - STATUS_ORDER[T.statusOf(b)] || T.lastActivity(b, now) - T.lastActivity(a, now));
}

function todayStats(ctx) {
  const today = { from: startOfDay(ctx.now), to: null };
  const tasks = Object.values(ctx.db.tasks).filter((t) => T.activeIn(t, ctx.now, today));
  return { ms: tasks.reduce((sum, t) => sum + T.totalMs(t, ctx.now, today), 0), count: tasks.length };
}

function renderStatus(ctx) {
  const { now } = ctx;
  const tasks = statusTasks(ctx);
  const forecasts = plan(ctx);
  const lines = [];
  if (!tasks.length) {
    lines.push(c.dim('  Nothing running or paused. Start something: ') + 'tmr start <task>');
  } else {
    const nameW = Math.min(32, Math.max(...tasks.map((t) => width(t.key))));
    const idW = Math.max(...tasks.map((t) => tid(t).length));
    for (const t of tasks) {
      const st = T.statusOf(t);
      let detail;
      if (st === T.RUNNING) {
        const s = T.openSession(t);
        detail = c.green(`▶ ${formatClock(T.sessionMs(s, now))}`) + c.dim(` since ${formatTime(new Date(s.start).getTime())}`);
      } else {
        detail = c.dim(`last active ${formatAgo(now - T.lastActivity(t, now))}`);
      }
      const desc = t.description ? c.dim(truncate(t.description, 40)) : '';
      const f = forecasts.get(t);
      const ftext = f ? planSummary(f) : '';
      const due = ftext ? `${f.due != null ? c.dim(`due ${stamp(f.due, ctx.db.config)} · `) : ''}${ftext}` : '';
      lines.push(
        flow(
          [
            `  ${pad(c.dim(tid(t)), idW, 'right')}  ${pad(statusBadge(st), 10)}  ${pad(c.bold(truncate(t.key, nameW)), nameW)}`,
            pad(detail, 24),
            durShown(T.totalMs(t, now), ctx.db.config, { task: t }),
            due,
            desc,
          ],
          { indent: idW + 4 },
        ),
      );
    }
  }
  const today = todayStats(ctx);
  lines.push('');
  const behind = behindNote(forecasts);
  lines.push(flow([`  ${c.dim('Today')} ${c.bold(dur(today.ms))} ${c.dim(`across ${today.count} task${today.count === 1 ? '' : 's'}`)}`, behind && c.red(behind)], { indent: 2 }));
  return lines.join('\n');
}

/** One line for shell prompts / tmux / status bars. Empty output when nothing runs. */
function renderShort(ctx) {
  const running = byStatus(ctx.db, ctx.now, T.RUNNING).sort((a, b) => T.lastActivity(b, ctx.now) - T.lastActivity(a, ctx.now));
  if (!running.length) return '';
  const [first] = running;
  const more = running.length > 1 ? ` +${running.length - 1}` : '';
  return `${statusIcon(T.RUNNING)} ${first.key} ${formatClock(T.sessionMs(T.openSession(first), ctx.now))}${more}`;
}

function statusJson(ctx) {
  const { now } = ctx;
  const secs = (ms) => Math.floor(ms / 1000);
  const today = todayStats(ctx);
  const forecasts = plan(ctx);
  return {
    tasks: statusTasks(ctx).map((t) => {
      const s = T.openSession(t);
      const f = forecasts.get(t);
      return {
        id: tid(t),
        key: t.key,
        status: T.statusOf(t),
        description: t.description,
        since: s ? s.start : null,
        sessionSeconds: s ? secs(T.sessionMs(s, now)) : null,
        totalSeconds: secs(T.totalMs(t, now)),
        overThreshold: isOver(T.totalMs(t, now), ctx.db.config, t),
        lastActivity: new Date(T.lastActivity(t, now)).toISOString(),
        due: t.due ?? null,
        estimateSeconds: t.estimate ? secs(t.estimate) : null,
        targetSeconds: f?.target != null ? secs(f.target) : null,
        missingSeconds: f?.remaining != null ? secs(f.remaining) : null,
        forecast: f?.state ?? null,
        leftSeconds: f?.available != null ? secs(f.available) : null,
        slackSeconds: f?.slack != null ? secs(f.slack) : null,
      };
    }),
    today: { seconds: secs(today.ms), tasks: today.count },
  };
}

export async function status(ctx) {
  const { values } = ctx;
  if ([values.json, values.short, values.watch].filter(Boolean).length > 1) {
    throw new InputError('Use only one of --json, --short, --watch');
  }
  if (values.json) return void process.stdout.write(JSON.stringify(statusJson(ctx), null, 2) + '\n');
  if (values.short) {
    const line = renderShort(ctx);
    if (line) ok(line);
    return;
  }
  if (!values.watch) return void ok(renderStatus(ctx));
  return watch(ctx, renderStatus);
}

/**
 * Live view: redraw render(ctx) every second until Ctrl+C, reloading the data
 * each time so changes made from other terminals show up. The first frame is
 * rendered before anything else, so bad input (an unknown task) fails normally.
 */
async function watch(ctx, render) {
  let body = render(ctx);
  const out = process.stdout;
  out.write('\x1b[?25l'); // hide cursor
  const restore = () => {
    out.write('\x1b[?25h\n');
    process.exit(0);
  };
  process.on('SIGINT', restore);
  process.on('SIGTERM', restore);
  // Lines wider than the window would wrap and scroll the frame, so cut them instead.
  const draw = () => {
    const frame = `${body}\n\n${c.dim('  Watching · Ctrl+C to quit')}`;
    out.write('\x1b[H\x1b[2J' + frame.split('\n').map((l) => clip(l, termWidth())).join('\n') + '\n');
  };
  const refresh = () => {
    ctx.now = Date.now();
    try {
      ctx.db = load(); // pick up changes made from other terminals
      body = render(ctx);
    } catch (err) {
      body = c.red(`  ${err.message}`);
    }
  };
  // Redraw right away when the window is resized, not on the next tick.
  out.on('resize', () => {
    refresh();
    draw();
  });
  for (;;) {
    draw();
    await new Promise((r) => setTimeout(r, 1000));
    refresh();
  }
}

// ───────────────────────── reports ─────────────────────────

/**
 * A moment for a table cell, always with the date ("04/12 00:01") so rows read
 * the same across midnight; "—" when there is none (dimmed in the terminal).
 */
function stamp(t, cfg, { plain = false } = {}) {
  if (t == null) return plain ? '—' : c.dim('—');
  return `${formatDate(t, cfg.dateFormat)} ${formatTime(t)}`;
}

/** Hourly rate and rounding for report/export: flags win over the config. */
function billing(values, cfg) {
  const rate = values.rate != null ? Number(values.rate) : Number(cfg.rate) || 0;
  if (Number.isNaN(rate) || rate < 0) throw new InputError(`Invalid rate "${values.rate}"`);
  const roundSpec = values.round ?? cfg.round;
  const round = roundSpec ? parseDuration(roundSpec) : 0;
  return { rate, round };
}

export function report(ctx) {
  if (ctx.values.watch) return watch(ctx, renderReport);
  ok(renderReport(ctx));
}

function renderReport(ctx) {
  const { db, now, values, positionals } = ctx;
  const cfg = db.config;
  const pattern = positionals[0];
  const { tasks, range, statuses } = select(ctx, pattern);

  const { rate, round } = billing(values, cfg);

  const filters = [
    pattern && pattern !== 'all' && `"${pattern}"`,
    statuses && statuses.join('/'),
    range && range.label,
  ].filter(Boolean);

  if (!tasks.length) {
    return c.dim(`No tasks${filters.length ? ` matching ${filters.join(' · ')}` : ' yet. Start one with: tmr start <task>'}`);
  }

  // On a narrow terminal, columns go in `drop` order (highest first); Status shrinks to its icon.
  const columns = [
    { header: 'ID', align: 'right' },
    { header: 'Status', compact: { at: 8, header: '', cell: (v) => v.replace(/ \w+/, '') } },
    { header: 'Task', max: 32, flex: true, min: 10 },
    { header: 'Description', max: 40, flex: true, min: 8, drop: 7 },
    { header: 'First start', align: 'center', drop: 9 },
    { header: 'Last pause', align: 'center', drop: 10 },
    { header: 'Duration', align: 'right' },
  ];
  if (rate) columns.push({ header: 'Amount', align: 'right', drop: 5 });
  const forecasts = plan(ctx);
  const targeted = tasks.some((t) => targetMs(t, cfg));
  const dated = tasks.some((t) => t.due);
  if (targeted) columns.push({ header: 'Missing', align: 'right', drop: 3 });
  if (dated) {
    columns.push(
      { header: 'Due', align: 'center', drop: 6 },
      { header: 'Left', align: 'right', drop: 4 },
      { header: 'Forecast', flex: true, min: 10, drop: 2 },
    );
  }

  let total = 0;
  const rows = tasks.map((t) => {
    const ms = roundUp(T.totalMs(t, now, range), round);
    total += ms;
    const st = T.statusOf(t);
    const time = durShown(ms, cfg, { running: st === T.RUNNING, task: t });
    const row = [
      c.dim(tid(t)),
      statusBadge(st),
      t.key,
      t.description || c.dim('—'),
      stamp(T.firstStart(t), cfg),
      stamp(T.lastPause(t), cfg),
      time,
    ];
    if (rate) row.push(money((ms / 3_600_000) * rate, cfg));
    if (targeted) row.push(missingText(t, ctx));
    if (dated) {
      const f = forecasts.get(t);
      row.push(stamp(t.due ? new Date(t.due).getTime() : null, cfg), leftText(t.due && f), t.due && f ? forecastText(f) : c.dim('—'));
    }
    return row;
  });
  // With the default status order, a line separates finished tasks from the rest.
  if ((values.sort ?? 'status') === 'status') {
    const firstDone = tasks.findIndex((t) => T.statusOf(t) === T.FINISHED);
    if (firstDone > 0) rows.splice(firstDone, 0, SEPARATOR);
  }

  const left = [`${tasks.length} task${tasks.length === 1 ? '' : 's'}`, ...statusCounts(tasks)].join(c.dim(' · '));
  let right = `${c.dim('Total')} ${c.bold(dur(total))}`;
  if (rate) right += `  ${c.dim('·')}  ${c.bold(money((total / 3_600_000) * rate, cfg))}`;
  const footer = [[left, right]];
  const notes = [
    filters.length && `${c.dim('Filter:')} ${filters.join(c.dim(' · '))}`,
    round && c.dim(`each task rounded up to ${short(round)}`),
    rate && c.dim(`${money(rate, cfg)}/h`),
    targeted && cfg.threshold && c.dim(`target ${cfg.threshold} per task`),
    ...(dated ? planNotes(forecasts, cfg) : []),
  ].filter(Boolean);
  if (notes.length) footer.push([notes.join(c.dim(' · ')), '']);

  return table({ columns, rows, footer });
}

export function log(ctx) {
  if (ctx.values.watch) return watch(ctx, renderLog);
  ok(renderLog(ctx));
}

function renderLog(ctx) {
  const { db, now, positionals } = ctx;
  const cfg = db.config;
  const task = requireTask(db, positionals[0]);
  const st = T.statusOf(task);
  const lines = [];

  lines.push(`${c.dim(tid(task))}  ${c.bold(task.key)}  ${statusBadge(st)}`);
  if (task.description) lines.push(c.dim(task.description));
  const when = (t) => `${formatDate(t, cfg.dateFormat)} ${formatTime(t)}`;
  const first = T.firstStart(task);
  const paused = T.lastPause(task);
  const meta = [
    `created ${when(new Date(task.createdAt).getTime())}`,
    first != null ? `first started ${when(first)}` : 'not started yet',
    first != null && (paused != null ? `last paused ${when(paused)}` : 'never paused'),
    `${task.sessions.length} session${task.sessions.length === 1 ? '' : 's'}`,
    task.finishedAt && `finished ${formatDate(task.finishedAt, cfg.dateFormat)} ${formatTime(new Date(task.finishedAt).getTime())}`,
  ].filter(Boolean);
  lines.push(...wrapText(c.dim(meta.join(' · ')), termWidth()));
  if (hasPlan(task, cfg)) {
    const f = plan(ctx).get(task);
    const parts = [
      task.due && `due ${when(new Date(task.due).getTime())}`,
      f.target && `target ${short(f.target)}${task.estimate ? '' : ' (threshold)'}`,
      f.target && (f.remaining ? `${short(f.remaining)} missing` : 'target reached'),
    ].filter(Boolean);
    const ftext = task.due ? [f.available != null && f.state !== 'overdue' && `${formatSpan(f.available)} left`, forecastText(f)].filter(Boolean).join(c.dim(' · ')) : '';
    lines.push(...wrapText(c.dim(parts.join(' · ')) + (ftext ? ` ${c.dim('·')} ${ftext}` : ''), termWidth()));
  }
  lines.push('');

  const entries = [
    ...task.sessions.map((s, i) => ({ t: new Date(s.start).getTime(), kind: 'session', s, i })),
    ...task.adjustments.map((a) => ({ t: new Date(a.at).getTime(), kind: 'adjust', a })),
  ].sort((x, y) => x.t - y.t);

  if (!entries.length) {
    lines.push(c.dim('No time tracked yet.'));
    return lines.join('\n');
  }

  const rows = entries.map((e) => {
    if (e.kind === 'session') {
      const { s } = e;
      const end = s.end ? formatTime(new Date(s.end).getTime()) : c.green('now');
      const multiDay = s.end && startOfDay(new Date(s.end).getTime()) !== startOfDay(e.t);
      return [
        String(e.i + 1),
        formatDate(e.t, cfg.dateFormat),
        formatTime(e.t),
        multiDay ? `${end} ${c.dim(`(${formatDate(s.end, cfg.dateFormat)})`)}` : end,
        s.end ? dur(T.sessionMs(s, now)) : c.green(dur(T.sessionMs(s, now))),
        '',
      ];
    }
    const { a } = e;
    const sign = a.ms >= 0 ? c.green('+') : c.red('−');
    return [c.dim('±'), formatDate(e.t, cfg.dateFormat), c.dim('—'), c.dim('—'), `${sign}${dur(Math.abs(a.ms))}`, a.note || c.dim(a.ms >= 0 ? 'added' : 'subtracted')];
  });

  const hasNotes = rows.some((r) => r[5]);
  const columns = [
    { header: '#', align: 'right' },
    { header: 'Date', align: 'center' },
    { header: 'Start', align: 'center' },
    { header: 'End', align: 'center', drop: 2 },
    { header: 'Duration', align: 'right' },
  ];
  if (hasNotes) columns.push({ header: 'Note', max: 40, flex: true, drop: 3 });
  else rows.forEach((r) => r.pop());

  const total = T.totalMs(task, now);
  const totalText = isOver(total, cfg, task) ? durShown(total, cfg, { task }) : c.bold(dur(total));
  lines.push(table({ columns, rows, footer: [['', `${c.dim('Total')} ${totalText}`]] }));
  return lines.join('\n');
}

function exportRows(tasks, ctx, range, { rate, round }) {
  const isoOrNull = (t) => (t == null ? null : new Date(t).toISOString());
  const forecasts = plan(ctx);
  const secs = (v) => (v == null ? null : Math.floor(v / 1000));
  return tasks.map((t) => {
    const f = forecasts.get(t);
    const ms = roundUp(T.totalMs(t, ctx.now, range), round);
    const row = {
      id: tid(t),
      key: t.key,
      status: T.statusOf(t),
      description: t.description,
      firstActivity: new Date(T.firstActivity(t)).toISOString(),
      lastActivity: new Date(T.lastActivity(t, ctx.now)).toISOString(),
      firstStart: isoOrNull(T.firstStart(t)),
      lastPause: isoOrNull(T.lastPause(t)),
      seconds: Math.floor(ms / 1000),
      duration: dur(ms),
      overThreshold: isOver(ms, ctx.db.config, t),
      due: t.due ?? null,
      estimateSeconds: secs(t.estimate ?? null),
      targetSeconds: secs(f?.target ?? null),
      remainingSeconds: secs(f?.remaining ?? null),
      forecast: f?.state ?? null,
      leftSeconds: secs(f?.available ?? null),
      slackSeconds: secs(f?.slack ?? null),
    };
    if (rate) row.amount = Math.round((ms / 3_600_000) * rate * 100) / 100;
    return row;
  });
}

export function exportTasks(ctx) {
  const { values, positionals, db } = ctx;
  const format = (values.format ?? 'json').toLowerCase();
  const { tasks, range } = select(ctx, positionals[0]);
  const bill = billing(values, db.config);
  const rows = exportRows(tasks, ctx, range, bill);
  let text;

  if (format === 'json') {
    text = JSON.stringify(rows.map((r, i) => ({ ...r, sessions: tasks[i].sessions, adjustments: tasks[i].adjustments })), null, 2);
  } else if (format === 'csv') {
    const esc = (v) => (/[",\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));
    // New columns go at the end so scripts reading the old ones by position keep working.
    const head = ['task', 'status', 'description', 'first_activity', 'last_activity', 'seconds', 'duration', 'id', 'first_start', 'last_pause', 'due', 'estimate_seconds', 'forecast', 'target_seconds', 'missing_seconds'];
    if (bill.rate) head.push('amount');
    text = [
      head.join(','),
      ...rows.map((r) =>
        [r.key, r.status, r.description, r.firstActivity, r.lastActivity, r.seconds, r.duration, r.id, r.firstStart ?? '', r.lastPause ?? '', r.due ?? '', r.estimateSeconds ?? '', r.forecast ?? '', r.targetSeconds ?? '', r.remainingSeconds ?? '', ...(bill.rate ? [r.amount.toFixed(2)] : [])]
          .map(esc)
          .join(','),
      ),
    ].join('\n');
  } else if (format === 'md' || format === 'markdown') {
    const esc = (s) => String(s).replace(/\|/g, '\\|');
    const total = rows.reduce((s, r) => s + r.seconds * 1000, 0);
    const cfg = db.config;
    const head = ['ID', 'Status', 'Task', 'Description', 'First start', 'Last pause', 'Duration'];
    const align = ['---:', '---', '---', '---', ':---:', ':---:', '---:'];
    if (bill.rate) head.push('Amount'), align.push('---:');
    const targeted = tasks.some((t) => targetMs(t, cfg));
    const dated = tasks.some((t) => t.due);
    const forecasts = dated ? plan(ctx) : new Map();
    if (targeted) head.push('Missing'), align.push('---:');
    if (dated) head.push('Due', 'Left', 'Forecast'), align.push(':---:', '---:', '---');
    const line = (cells) => `| ${cells.join(' | ')} |`;
    const totalRow = ['', '', '', '', '', '**Total**', `**${dur(total)}**`];
    if (bill.rate) totalRow.push(`**${money((total / 3_600_000) * bill.rate, cfg)}**`);
    if (targeted) totalRow.push('');
    if (dated) totalRow.push('', '', '');
    const notes = [
      bill.round && `each task rounded up to ${short(bill.round)}`,
      bill.rate && `${money(bill.rate, cfg)}/h`,
      cfg.threshold && `target ${cfg.threshold} per task, ⚑ = reached`,
      dated && behindNote(forecasts),
      dated && cfg.workHours && `Left counts ${cfg.workHours} each day`,
    ].filter(Boolean);
    text = [
      line(head),
      line(align),
      ...rows.map((r, i) => {
        const cells = [
          r.id,
          r.status,
          esc(r.key),
          esc(r.description || '—'),
          stamp(T.firstStart(tasks[i]), cfg, { plain: true }),
          stamp(T.lastPause(tasks[i]), cfg, { plain: true }),
          r.overThreshold ? `${r.duration} ⚑` : r.duration,
        ];
        if (bill.rate) cells.push(money(r.amount, cfg));
        if (targeted) cells.push(missingText(tasks[i], ctx, { plain: true }));
        if (dated) {
          const f = forecasts.get(tasks[i]);
          cells.push(stamp(r.due ? new Date(r.due).getTime() : null, cfg, { plain: true }), leftText(r.due && f, { plain: true }), r.due && f ? forecastText(f, { plain: true }) : '—');
        }
        return line(cells);
      }),
      line(totalRow),
      ...(notes.length ? ['', `_${notes.join(' · ')}_`] : []),
    ].join('\n');
  } else {
    throw new InputError(`Unknown format "${format}". Use: json, csv, md`);
  }

  if (values.output) {
    fs.writeFileSync(values.output, text + '\n');
    ok(`${c.green('✔')} Exported ${rows.length} task${rows.length === 1 ? '' : 's'} to ${values.output}`);
  } else {
    process.stdout.write(text + '\n');
  }
}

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

// ───────────────────────── planning ─────────────────────────

/** Tasks for due/target --all: every unfinished task, or the statuses in --status. */
function planTargets(ctx, what) {
  const { db, now, values } = ctx;
  const statuses = parseStatuses(values.status) ?? [T.RUNNING, T.PAUSED, T.IDLE];
  const targets = byStatus(db, now, ...statuses).sort((a, b) => a.id - b.id);
  if (!targets.length) {
    throw new T.TaskError(values.status ? `No ${statuses.join('/')} tasks` : `No unfinished tasks to give ${what}. To include finished ones: -s finished`);
  }
  return targets;
}

/** Set (or clear) the same deadline or target on many tasks, then show each forecast. */
function setAll(ctx, { field, what, parse, show }) {
  const { positionals, values } = ctx;
  const text = positionals.join(' ').trim();
  if (values.clear && text) throw new InputError(`Give ${what} or --clear, not both`);
  if (!values.clear && !text) throw new InputError(`Missing ${what}. Use: tmr ${field === 'due' ? 'due --all <when>' : 'target --all <time>'}`);
  const value = values.clear ? null : parse(text); // parse first: bad input changes nothing
  const targets = planTargets(ctx, what);
  for (const t of targets) t[field] = value;
  ctx.dirty = true;
  if (values.clear) ok(`${c.green('✔')} Cleared the ${field === 'due' ? 'deadline' : 'own target'} of ${targets.length} task${targets.length === 1 ? '' : 's'}`);
  else {
    ok(`${c.green('✔')} ${targets.length} task${targets.length === 1 ? '' : 's'} ${show(value)}`);
    const forecasts = plan(ctx);
    const w = Math.min(32, Math.max(...targets.map((t) => width(t.key))));
    for (const t of targets) {
      const f = forecasts.get(t);
      ok(flow([`  ${pad(c.dim(tid(t)), 4, 'right')}  ${pad(c.bold(truncate(t.key, w)), w)}`, (f && planSummary(f)) || missingText(t, ctx)], { indent: 8 }));
    }
    const behind = behindNote(forecasts);
    if (behind) ok(`  ${c.red(behind)}`);
  }
  ok(c.dim(`${targets.length} task${targets.length === 1 ? '' : 's'} changed · tmr undo reverts all of them`));
}

/** Every unfinished task with a deadline or a target, in the order the forecast works them. */
function listPlan(ctx) {
  const cfg = ctx.db.config;
  const forecasts = plan(ctx);
  const open = [...forecasts.entries()].filter(([t]) => !t.finishedAt);
  if (!open.length) return void ok(c.dim('No deadlines or targets yet. Set one: tmr due <task> "05/12 18:00"  (or tmr due --all <when>)'));
  open.sort(([, a], [, b]) => (a.due ?? Infinity) - (b.due ?? Infinity));
  const w = Math.min(32, Math.max(...open.map(([t]) => width(t.key))));
  for (const [t, f] of open) {
    const due = f.due != null ? stamp(f.due, cfg) : c.dim('no deadline');
    const missing = f.target ? (f.remaining ? `${short(f.remaining)} missing` : c.green('✔ reached')) : c.dim('no target');
    const left = f.due != null ? (f.state === 'overdue' ? '' : `${formatSpan(f.available)} left`) : '';
    ok(flow([`  ${pad(c.dim(tid(t)), 4, 'right')}  ${pad(c.bold(truncate(t.key, w)), w)}`, pad(due, 11), pad(missing, 16), pad(left, 13), f.due != null ? forecastText(f) : ''], { indent: 8 }));
  }
  const notes = planNotes(forecasts, cfg);
  if (notes.length) ok(`\n  ${notes.join(c.dim(' · '))}`);
}

/** Show or set a task's deadline (--all: every unfinished task; no task: list them). */
export function due(ctx) {
  const { db, now, positionals, values } = ctx;
  if (values.all) {
    return setAll(ctx, {
      field: 'due',
      what: 'a deadline',
      parse: (text) => new Date(parseDue(text, now, db.config.dateFormat)).toISOString(),
      show: (v) => `due ${c.bold(stamp(new Date(v).getTime(), db.config))}`,
    });
  }
  if (values.status) throw new InputError('--status only works together with --all');
  if (!positionals.length) {
    if (values.clear) throw new InputError('Say which task, or use --all to clear every deadline');
    return listPlan(ctx);
  }
  const [key, ...rest] = positionals;
  const task = requireTask(db, key);
  const text = rest.join(' ').trim();
  const cfg = db.config;
  if (values.clear) {
    if (text) throw new InputError('Give a deadline or --clear, not both');
    task.due = null;
    ok(`${c.green('✔')} Cleared the deadline of ${name(task)}`);
    ctx.dirty = true;
    return;
  }
  if (!text) {
    if (!task.due) return void ok(c.dim(`"${task.key}" has no deadline. Set one: tmr due ${tid(task)} "05/12 18:00"`));
    ok(`${name(task)} is due ${stamp(new Date(task.due).getTime(), cfg)}`);
    showPlan(ctx, task);
    return;
  }
  const t = parseDue(text, now, cfg.dateFormat);
  task.due = new Date(t).toISOString();
  ctx.dirty = true;
  const when = t > now ? c.dim(`(in ${formatSpan(t - now)})`) : c.red(`(${formatSpan(now - t)} ago)`);
  ok(`${c.green('✔')} ${name(task)} is due ${c.bold(stamp(t, cfg))} ${when}`);
  showPlan(ctx, task);
  if (!targetMs(task, cfg) && T.statusOf(task) !== T.FINISHED) {
    ok(c.dim(`  Set a target to know if it fits: tmr config threshold 8h (every task) or tmr target ${tid(task)} 4h`));
  }
}

/** Show or set how much work a task needs (--all: every unfinished task; no task: list them). */
export function estimate(ctx) {
  const { db, positionals, values } = ctx;
  if (values.all) {
    return setAll(ctx, { field: 'estimate', what: 'a target', parse: parseEstimate, show: (v) => `now target ${c.bold(short(v))} each` });
  }
  if (values.status) throw new InputError('--status only works together with --all');
  if (!positionals.length) {
    if (values.clear) throw new InputError('Say which task, or use --all to clear every own target');
    return listPlan(ctx);
  }
  const [key, time, ...extra] = positionals;
  const task = requireTask(db, key);
  if (extra.length) throw new InputError('Too many arguments. Use: tmr target <task> <time>, e.g. tmr target api 12h');
  const cfg = db.config;
  const fallback = cfg.threshold ? `the threshold (${cfg.threshold})` : 'no target (no threshold is set)';
  if (values.clear) {
    if (time) throw new InputError('Give a target or --clear, not both');
    task.estimate = null;
    ok(`${c.green('✔')} ${name(task)} uses ${fallback} again`);
    ctx.dirty = true;
    return;
  }
  const describeTarget = () =>
    `${c.dim(`· tracked ${short(T.totalMs(task, ctx.now))} · missing`)} ${missingText(task, ctx)}`;
  if (!time) {
    if (!task.estimate) {
      ok(`${name(task)} uses ${fallback}${cfg.threshold ? ' ' + describeTarget() : ''}`);
      ok(c.dim(`  Give it its own: tmr target ${tid(task)} 12h`));
    } else ok(`${name(task)} has its own target ${c.bold(short(task.estimate))} ${describeTarget()}`);
    if (task.due) showPlan(ctx, task);
    return;
  }
  task.estimate = parseEstimate(time);
  ctx.dirty = true;
  ok(`${c.green('✔')} ${name(task)} now has its own target ${c.bold(short(task.estimate))} ${describeTarget()}`);
  if (task.due) showPlan(ctx, task);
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

// ───────────────────────── setup ─────────────────────────

const CONFIG_HELP = {
  exclusive: 'true|false  Starting a task pauses every other running task',
  dateFormat: 'dd/mm|mm/dd|iso  How dates are shown and parsed',
  rate: 'number  Default hourly rate for reports (0 = off)',
  currency: 'text  Currency symbol for amounts',
  round: 'duration  Round each task up in reports, e.g. 15m (empty = off)',
  threshold: 'duration  Hours each task should get: Missing column, deadline forecasts, ⚑ once reached, e.g. 8h (empty = off)',
  workHours: 'HH:MM-HH:MM  Deadline forecasts only count these hours of each day, e.g. 09:00-18:00 (empty = all day)',
  color: 'auto|always|never  Colored output',
};

function coerceConfig(key, value) {
  switch (key) {
    case 'exclusive':
      if (!/^(true|false|yes|no|on|off|1|0)$/i.test(value)) throw new InputError('exclusive must be true or false');
      return /^(true|yes|on|1)$/i.test(value);
    case 'dateFormat':
      if (!['dd/mm', 'mm/dd', 'iso'].includes(value)) throw new InputError('dateFormat must be dd/mm, mm/dd or iso');
      return value;
    case 'rate': {
      const n = Number(value);
      if (Number.isNaN(n) || n < 0) throw new InputError('rate must be a positive number');
      return n;
    }
    case 'round':
      if (value) parseDuration(value);
      return value;
    case 'threshold':
      // "0" or "" turns it off
      return value && parseDuration(value) > 0 ? value : '';
    case 'workHours': {
      if (!value) return '';
      const { start, end } = parseWorkHours(value);
      const hm = (min) => `${String(Math.floor(min / 60)).padStart(2, '0')}:${String(min % 60).padStart(2, '0')}`;
      return `${hm(start)}-${hm(end)}`;
    }
    case 'color':
      if (!['auto', 'always', 'never'].includes(value)) throw new InputError('color must be auto, always or never');
      return value;
    default:
      return value;
  }
}

export function config(ctx) {
  const { db, positionals, values } = ctx;
  const [key, value] = positionals;
  if (key && !(key in DEFAULT_CONFIG)) {
    throw new InputError(`Unknown setting "${key}". Available: ${Object.keys(DEFAULT_CONFIG).join(', ')}`);
  }
  if (!key) {
    const kw = Math.max(...Object.keys(DEFAULT_CONFIG).map((k) => k.length));
    for (const [k, help] of Object.entries(CONFIG_HELP)) {
      const v = db.config[k];
      const shown = v === '' ? c.dim('(off)') : String(v);
      const changed = v !== DEFAULT_CONFIG[k] ? c.cyan(' *') : '';
      ok(`  ${pad(c.bold(k), kw)}  ${pad(shown + changed, 10)}  ${c.dim(help)}`);
    }
    ok(c.dim(`\n  Data file: ${dbPath()}`));
    return;
  }
  if (values.unset) {
    db.config[key] = DEFAULT_CONFIG[key];
    ok(`${c.green('✔')} ${key} reset to ${JSON.stringify(DEFAULT_CONFIG[key])}`);
    ctx.dirty = true;
    return;
  }
  if (value === undefined) {
    ok(String(db.config[key]));
    return;
  }
  db.config[key] = coerceConfig(key, value);
  ok(`${c.green('✔')} ${key} = ${JSON.stringify(db.config[key])}`);
  ctx.dirty = true;
}

/** Import from the `time-tracker-cli` package (the `timer` command). */
export function importOld(ctx) {
  const { db, positionals, values, now } = ctx;
  const file = positionals[0] ?? path.join(os.homedir(), '.config', 'configstore', 'time-tracker-cli.json');
  let data;
  try {
    data = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (err) {
    throw new InputError(`Could not read ${file}: ${err.code === 'ENOENT' ? 'file not found' : err.message}`);
  }
  const old = data.tasks ?? {};
  let imported = 0;
  let skipped = 0;
  for (const [key, ot] of Object.entries(old)) {
    if (findTask(db, key) && !values.force) {
      skipped++;
      warn(`Skipped "${key}" (already exists, use --force to overwrite)`);
      continue;
    }
    const timings = ot.timings ?? (ot.start ? [{ start: ot.start, stop: ot.stop }] : []);
    const sessions = timings
      .filter((t) => t.start)
      .map((t) => ({ start: new Date(t.start).toISOString(), ...(t.stop ? { end: new Date(t.stop).toISOString() } : {}) }));
    // only the last session may be open
    sessions.forEach((s, i) => {
      if (!s.end && i < sessions.length - 1) s.end = sessions[i + 1].start;
    });
    const createdAt = sessions[0]?.start ?? new Date(now).toISOString();
    const last = sessions.at(-1);
    const task = {
      key,
      description: ot.description ?? '',
      createdAt,
      finishedAt: ot.status === 'FINISHED' && last?.end ? last.end : null,
      sessions,
      adjustments: [],
    };
    if (!values['dry-run']) addTask(db, task);
    imported++;
    ok(`  ${statusBadge(T.statusOf(task))}  ${pad(key, 24)} ${dur(T.totalMs(task, now))}`);
  }
  ok(
    `${c.green('✔')} ${values['dry-run'] ? 'Would import' : 'Imported'} ${imported} task${imported === 1 ? '' : 's'}` +
      (skipped ? c.dim(` · ${skipped} skipped`) : '') +
      c.dim(` from ${file}`),
  );
  if (!values['dry-run'] && imported) ctx.dirty = true;
}

export function undo(ctx) {
  const when = swapWithBackup();
  const db = load();
  const n = Object.keys(db.tasks).length;
  ok(`${c.green('↶')} Restored the version saved at ${formatTime(when)} ${c.dim(`(${n} task${n === 1 ? '' : 's'})`)}`);
  ok(c.dim('  Run `tmr undo` again to redo.'));
}

export function completion(ctx, commands) {
  const shell = ctx.positionals[0] ?? path.basename(process.env.SHELL ?? 'zsh');
  if (shell === 'zsh') {
    process.stdout.write(`#compdef tmr
# Add to ~/.zshrc (after compinit):  source <(tmr completion zsh)
_tmr() {
  if (( CURRENT == 2 )); then
    local -a cmds
    cmds=(\${(f)"$(tmr _complete commands 2>/dev/null)"})
    _describe 'command' cmds
  else
    local -a keys
    keys=(\${(f)"$(tmr _complete tasks 2>/dev/null)"})
    compadd -- "\${keys[@]}"
  fi
}
compdef _tmr tmr
`);
  } else if (shell === 'bash') {
    process.stdout.write(`# Add to ~/.bashrc:  source <(tmr completion bash)
_tmr() {
  local cur=\${COMP_WORDS[COMP_CWORD]} IFS=$'\\n' k
  cur=\${cur//\\\\/}
  COMPREPLY=()
  if [ "$COMP_CWORD" -eq 1 ]; then
    COMPREPLY=($(compgen -W "$(tmr _complete names 2>/dev/null)" -- "$cur"))
  else
    while IFS= read -r k; do
      [[ $k == "$cur"* ]] && COMPREPLY+=("$(printf '%q' "$k")")
    done < <(tmr _complete tasks 2>/dev/null)
  fi
}
complete -F _tmr tmr
`);
  } else {
    throw new InputError(`Unsupported shell "${shell}". Use zsh or bash`);
  }
}

export function complete(ctx, commands) {
  const what = ctx.positionals[0];
  if (what === 'tasks') {
    const tasks = Object.values(ctx.db.tasks).sort((a, b) => T.lastActivity(b, ctx.now) - T.lastActivity(a, ctx.now));
    process.stdout.write(tasks.map((t) => t.key).join('\n') + '\n');
  } else if (what === 'commands') {
    process.stdout.write(commands.filter((cm) => !cm.hidden).map((cm) => `${cm.name}:${cm.summary.replace(/:/g, '\\:')}`).join('\n') + '\n');
  } else if (what === 'names') {
    process.stdout.write(commands.filter((cm) => !cm.hidden).flatMap((cm) => [cm.name, ...cm.aliases]).join('\n') + '\n');
  }
}
