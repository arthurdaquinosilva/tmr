// Task model. A task is plain JSON:
// { key, description, tags, createdAt, finishedAt, due, estimate, sessions: [{start, end?}], adjustments: [{ms, at, note}] }
// tags are short labels like "clientA" (shown as +clientA), unique ignoring case.
// due is an ISO date or null; estimate is this task's own target (hours it should get), in ms,
// or null to use the threshold setting. Users see it as the task's "target".
// Status is derived, never stored, so it can't drift out of sync with the data.

import { formatDuration, formatTime } from './time.js';

export const RUNNING = 'running';
export const PAUSED = 'paused';
export const FINISHED = 'finished';
export const IDLE = 'idle';
export const STATUSES = [RUNNING, PAUSED, IDLE, FINISHED];

export class TaskError extends Error {}

const ms = (d) => new Date(d).getTime();
const iso = (t) => new Date(t).toISOString();

export function createTask(key, now) {
  return { id: null, key, description: '', tags: [], createdAt: iso(now), finishedAt: null, due: null, estimate: null, sessions: [], adjustments: [] };
}

export function openSession(task) {
  const s = task.sessions.at(-1);
  return s && !s.end ? s : null;
}

export function statusOf(task) {
  if (openSession(task)) return RUNNING;
  if (task.finishedAt) return FINISHED;
  if (task.sessions.length) return PAUSED;
  return IDLE;
}

function assertNotFuture(at, now) {
  if (at > now + 1000) throw new TaskError('That time is in the future');
}

function lastEnd(task) {
  const s = task.sessions.at(-1);
  return s ? ms(s.end ?? s.start) : null;
}

export function start(task, at, now) {
  if (openSession(task)) {
    throw new TaskError(`"${task.key}" is already running (since ${formatTime(ms(openSession(task).start))})`);
  }
  assertNotFuture(at, now);
  const prev = lastEnd(task);
  if (prev != null && at < prev) {
    throw new TaskError(`Can't start before the previous session ended (${formatTime(prev)})`);
  }
  const before = statusOf(task);
  task.sessions.push({ start: iso(at) });
  task.finishedAt = null;
  return { before };
}

export function pause(task, at, now) {
  const s = openSession(task);
  if (!s) {
    const st = statusOf(task);
    throw new TaskError(`"${task.key}" is not running (it's ${st})`);
  }
  assertNotFuture(at, now);
  if (at < ms(s.start)) throw new TaskError(`Can't stop before the session started (${formatTime(ms(s.start))})`);
  s.end = iso(at);
  return s;
}

export function finish(task, at, now) {
  if (task.finishedAt) throw new TaskError(`"${task.key}" is already finished`);
  const s = openSession(task);
  if (s) pause(task, at, now);
  task.finishedAt = iso(s ? at : now);
  return s;
}

/** Throw away the session that is currently running (started by mistake). */
export function cancel(task) {
  const s = openSession(task);
  if (!s) throw new TaskError(`"${task.key}" has no running session to cancel`);
  task.sessions.pop();
  return s;
}

export function adjust(task, delta, note, now) {
  const total = totalMs(task, now);
  if (total + delta < 0) {
    throw new TaskError(`Can't subtract ${formatDuration(-delta, { compact: true })}, "${task.key}" only has ${formatDuration(total, { compact: true })}`);
  }
  task.adjustments.push({ ms: delta, at: iso(now), note: note || '' });
}

export function sessionMs(s, now, range) {
  let a = ms(s.start);
  let b = s.end ? ms(s.end) : now;
  if (range) {
    if (range.from != null) a = Math.max(a, range.from);
    if (range.to != null) b = Math.min(b, range.to);
  }
  return Math.max(0, b - a);
}

const inRange = (t, range) => !range || ((range.from == null || t >= range.from) && (range.to == null || t < range.to));

export function totalMs(task, now, range = null) {
  let total = 0;
  for (const s of task.sessions) total += sessionMs(s, now, range);
  for (const a of task.adjustments) if (inRange(ms(a.at), range)) total += a.ms;
  return total;
}

/** Did anything happen on this task inside the range? */
export function activeIn(task, now, range) {
  if (!range) return true;
  if (task.sessions.some((s) => sessionMs(s, now, range) > 0)) return true;
  if (task.adjustments.some((a) => inRange(ms(a.at), range))) return true;
  return false;
}

/** Did this task start (first activity) inside the range? */
export function startedIn(task, range) {
  return inRange(firstActivity(task), range);
}

/** When the task was first started (its first session), or null if it never ran. */
export function firstStart(task) {
  return task.sessions[0] ? ms(task.sessions[0].start) : null;
}

/** When the task was last paused or stopped (end of its latest closed session), or null. */
export function lastPause(task) {
  for (let i = task.sessions.length - 1; i >= 0; i--) if (task.sessions[i].end) return ms(task.sessions[i].end);
  return null;
}

export function firstActivity(task) {
  const times = [ms(task.createdAt)];
  if (task.sessions[0]) times.push(ms(task.sessions[0].start));
  if (task.adjustments[0]) times.push(ms(task.adjustments[0].at));
  return Math.min(...times);
}

export function lastActivity(task, now) {
  if (openSession(task)) return now;
  const times = [ms(task.createdAt)];
  const s = task.sessions.at(-1);
  if (s) times.push(ms(s.end ?? s.start));
  const a = task.adjustments.at(-1);
  if (a) times.push(ms(a.at));
  if (task.finishedAt) times.push(ms(task.finishedAt));
  return Math.max(...times);
}

// ───────────────────────── deadlines ─────────────────────────

/**
 * Will each task make its deadline? Unfinished tasks with a deadline still ahead
 * are worked earliest deadline first, starting now, in `lanes` tasks at once (1:
 * one after another); each goes to the lane that frees up first and needs what is
 * missing to reach its target (tasks without a target add nothing).
 * Overdue tasks are only flagged: their work doesn't count against later ones.
 * `available(from, to)` says how much working time lies between two moments
 * (all of it by default); `target(task)` gives the hours a task should get, or null.
 *
 * Returns a Map task → forecast, only for tasks with a deadline or a target:
 *   { state, due, target, tracked, remaining, over, left, available, before, slack, late }
 * state: on-track | at-risk | overdue | open (deadline, no target) |
 *        no-due (target only) | on-time | late (finished) | done (finished, no deadline)
 * available: working time until the deadline; before: work queued ahead of it in its lane;
 * lanes: how many tasks the forecast assumed are worked at once.
 * slack: available - before - remaining (negative = that much short).
 */
export function forecast(tasks, now, available = (a, b) => Math.max(0, b - a), target = (t) => t.estimate ?? null, { lanes = 1 } = {}) {
  lanes = Math.max(1, Math.floor(lanes) || 1);
  const out = new Map();
  const queue = [];
  for (const t of tasks) {
    const due = t.due ? ms(t.due) : null;
    const goal = target(t);
    if (due == null && goal == null) continue;
    const tracked = totalMs(t, now);
    const f = {
      state: null,
      due,
      target: goal,
      tracked,
      remaining: goal != null ? Math.max(0, goal - tracked) : null,
      over: goal != null ? Math.max(0, tracked - goal) : 0,
      left: due != null ? due - now : null,
      available: null,
      before: null,
      slack: null,
      late: null,
      lanes,
    };
    out.set(t, f);
    if (t.finishedAt) {
      if (due == null) f.state = 'done';
      else {
        f.late = ms(t.finishedAt) - due;
        f.state = f.late > 0 ? 'late' : 'on-time';
      }
    } else if (due == null) f.state = 'no-due';
    else queue.push(f);
  }
  queue.sort((a, b) => a.due - b.due);
  const load = Array(lanes).fill(0); // work queued in each lane
  for (const f of queue) {
    // An overdue task is flagged on its own; its work doesn't push back every later deadline.
    if (f.due <= now) {
      f.state = 'overdue';
      continue;
    }
    const lane = load.indexOf(Math.min(...load));
    f.before = load[lane];
    load[lane] += f.remaining ?? 0;
    f.available = available(now, f.due);
    f.slack = f.available - load[lane];
    if (f.target == null) f.state = f.slack < 0 ? 'at-risk' : 'open';
    else if (f.remaining === 0) f.state = 'on-track'; // nothing left to do: it fits whatever comes first
    else f.state = f.slack < 0 ? 'at-risk' : 'on-track';
  }
  return out;
}

/** States that mean a deadline is missed or about to be. */
export const BEHIND = ['at-risk', 'overdue'];
