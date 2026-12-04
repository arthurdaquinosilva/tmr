// Task model. A task is plain JSON:
// { key, description, createdAt, finishedAt, sessions: [{start, end?}], adjustments: [{ms, at, note}] }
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
  return { id: null, key, description: '', createdAt: iso(now), finishedAt: null, sessions: [], adjustments: [] };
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
