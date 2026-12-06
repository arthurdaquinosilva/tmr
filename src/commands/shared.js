// Helpers shared by the commands: task lookup, filters, forecasts and live views.

import * as T from '../tasks.js';
import { assignIds, load } from '../store.js';
import { InputError, addDays, formatDate, formatDuration, formatSpan, formatTime, parseBound, parseDay, parseDue, parseDuration, startOfDay, workTime } from '../time.js';
import { c, clip, ok, statusIcon, termHeight, termWidth } from '../ui.js';

export const dur = (ms) => formatDuration(ms);

/** The threshold setting in ms (0 = off): the hours every task should get. */
export const thresholdMs = (cfg) => (cfg.threshold ? parseDuration(cfg.threshold) : 0);
/** The hours this task should get: its own target, else the threshold (null = none). */
export const targetMs = (task, cfg) => task?.estimate ?? (thresholdMs(cfg) || null);
export const isOver = (ms, cfg, task = null) => {
  const limit = targetMs(task, cfg);
  return limit > 0 && ms >= limit;
};

/**
 * A duration as shown in a view: flagged with ⚑ when it reaches the task's target
 * (and red when color is on, so the flag also survives copy/paste), otherwise
 * green while running.
 */
export function durShown(ms, cfg, { running = false, task = null } = {}) {
  const text = dur(ms);
  if (isOver(ms, cfg, task)) return c.red(`${text} ⚑`);
  return running ? c.green(text) : text;
}
export const short = (ms) => formatDuration(ms, { compact: true });
/** "t3": the short id you can type instead of a task's name. */
export const tid = (task) => `t${task.id}`;
export const ID_RE = /^t(\d+)$/i;
export const name = (task) => `${c.bold(task.key)} ${c.dim(`(${tid(task)})`)}`;

/** Put a new task in the db and give it the next id. */
export function addTask(db, task) {
  db.tasks[task.key] = task;
  assignIds(db);
  return task;
}

// ───────────────────────── task lookup ─────────────────────────

/** Validate a task name typed by the user. */
export function taskKey(raw) {
  const key = String(raw ?? '').trim().replace(/\s+/g, ' ');
  if (!key) throw new InputError('Task name cannot be empty');
  if (ID_RE.test(key)) throw new InputError(`No task has the id "${key}". Names like t1 are reserved for task ids.`);
  if (key.length > 200) throw new InputError('Task name is too long (max 200 characters)');
  if (/[\u0000-\u001f\u007f]/.test(key)) throw new InputError('Task name cannot contain control characters');
  return key;
}

/** Find a task by id (t3) or by name, ignoring case. */
export function findTask(db, rawKey) {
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

/** Levenshtein distance, for "did you mean". */
export function editDistance(a, b) {
  const d = Array.from({ length: a.length + 1 }, (_, i) => [i, ...Array(b.length).fill(0)]);
  for (let j = 1; j <= b.length; j++) d[0][j] = j;
  for (let i = 1; i <= a.length; i++) {
    for (let j = 1; j <= b.length; j++) d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1, d[i - 1][j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
  }
  return d[a.length][b.length];
}

/** Names close to `word`: containing it, contained in it, or a typo away. Closest first. */
export function similarNames(word, names, { max = 3 } = {}) {
  const w = word.toLowerCase();
  const typo = Math.max(1, Math.min(3, Math.floor(w.length / 3)));
  return names
    .map((n) => {
      const l = n.toLowerCase();
      if (l === w) return null;
      const dist = editDistance(w, l);
      const near = dist <= typo || (w.length >= 3 && (l.includes(w) || w.includes(l)));
      return near ? { n, dist } : null;
    })
    .filter(Boolean)
    .sort((a, b) => a.dist - b.dist)
    .slice(0, max)
    .map((x) => x.n);
}

export function requireTask(db, rawKey) {
  const task = findTask(db, rawKey);
  if (task) return task;
  const key = taskKey(rawKey);
  const similar = similarNames(key, Object.values(db.tasks).map((t) => t.key));
  const hint = similar.length ? ` Did you mean ${similar.map((s) => `"${s}" (${tid(findTask(db, s))})`).join(', ')}?` : '';
  throw new T.TaskError(`No task named "${key}".${hint}`);
}

export function byStatus(db, now, ...statuses) {
  return Object.values(db.tasks).filter((t) => statuses.includes(T.statusOf(t)));
}

/** When the task is omitted, use the single running task. */
export function implicitRunning(db, now, verb) {
  const running = byStatus(db, now, T.RUNNING);
  if (running.length === 1) return running[0];
  if (!running.length) throw new T.TaskError(`Nothing is running. Tell me which task to ${verb}: tmr ${verb} <task>`);
  throw new T.TaskError(
    `${running.length} tasks are running (${running.map((t) => `"${t.key}"`).join(', ')}). Tell me which one: tmr ${verb} <task>`,
  );
}

/** "09:00" for today, "04/12 09:00" for another day. */
export function clockOrDate(t, ctx) {
  const time = formatTime(t);
  return startOfDay(t) === startOfDay(ctx.now) ? time : `${formatDate(t, ctx.db.config.dateFormat)} ${time}`;
}

// ───────────────────────── forgotten timers ─────────────────────────

/** Running tasks whose current session is longer than warnAfter: probably left on by mistake. */
export function forgotten(ctx) {
  const spec = ctx.db.config.warnAfter;
  const limit = spec ? parseDuration(spec) : 0;
  if (!limit) return [];
  return byStatus(ctx.db, ctx.now, T.RUNNING)
    .map((task) => ({ task, ms: T.sessionMs(T.openSession(task), ctx.now) }))
    .filter((x) => x.ms >= limit)
    .sort((a, b) => b.ms - a.ms);
}

/** "⚠ api has been running 14h 02m, since 04/12 09:00. Forgot to pause? tmr pause t1 --at 18:00" */
export function forgottenLines(ctx) {
  const cfg = ctx.db.config;
  return forgotten(ctx).map(({ task, ms }) => {
    const since = new Date(T.openSession(task).start).getTime();
    return (
      c.yellow(`⚠ ${task.key} has been running ${formatSpan(ms)}, since ${formatDate(since, cfg.dateFormat)} ${formatTime(since)}.`) +
      c.dim(` Forgot to pause? tmr pause ${tid(task)} --at <when you stopped>`)
    );
  });
}

// ───────────────────────── tags ─────────────────────────

const TAG_RE = /^[\p{L}_][\p{L}\p{N}_:./-]{0,39}$/u;

/** Validate a tag typed with or without its +. */
export function parseTag(raw) {
  const tag = String(raw).trim().replace(/^\+/, '');
  if (!TAG_RE.test(tag)) {
    throw new InputError(`Invalid tag "${raw}". Tags start with a letter and use letters, digits, _ : . / - (up to 40), e.g. +clientA`);
  }
  return tag;
}

/** Split typed words into tags (+word) and the rest (the description). */
export function splitTags(words) {
  const tags = [];
  const rest = [];
  for (const w of words.join(' ').split(/\s+/).filter(Boolean)) {
    if (/^\+[\p{L}_]/u.test(w)) tags.push(parseTag(w));
    else rest.push(w);
  }
  return { tags, description: rest.join(' ') };
}

export const hasTag = (task, tag) => task.tags.some((g) => g.toLowerCase() === tag.toLowerCase());

/** Add tags to a task, ignoring ones it has (case-insensitively). Returns the ones added. */
export function addTags(task, tags) {
  const added = [];
  for (const tag of tags) if (!hasTag(task, tag)) task.tags.push(tag), added.push(tag);
  return added;
}

/** "+clientA +billable" (dimmed), or '' without tags. */
export const tagText = (task, { plain = false } = {}) => {
  const text = task.tags.map((g) => `+${g}`).join(' ');
  return plain || !text ? text : c.cyan(text);
};

export function matcher(pattern) {
  if (!pattern || pattern === 'all') return () => true;
  if (pattern.startsWith('+')) {
    const tag = parseTag(pattern);
    return (t) => hasTag(t, tag);
  }
  const id = pattern.match(ID_RE);
  if (id) return (t) => t.id === Number(id[1]);
  if (pattern.includes('*')) {
    const re = new RegExp('^' + pattern.split('*').map((p) => p.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('.*') + '$', 'i');
    return (t) => re.test(t.key);
  }
  const lower = pattern.toLowerCase();
  return (t) => t.key.toLowerCase().includes(lower);
}

export function parseStatuses(list) {
  if (!list) return null;
  const out = list.split(',').map((s) => s.trim().toLowerCase()).filter(Boolean);
  for (const s of out) {
    if (!T.STATUSES.includes(s)) throw new InputError(`Unknown status "${s}". Use: ${T.STATUSES.join(', ')}`);
  }
  return out;
}

export function parseRange(values, now, cfg) {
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
  const to = until ? (until.exact ? until.t : addDays(until.t, 1)) : null;
  if (from != null && to != null && to <= from) throw new InputError('--until must be after --since');
  const show = (b, t) => formatDate(t, cfg.dateFormat) + (b.exact ? ` ${formatTime(t)}` : '');
  const label = [since && `since ${show(since, from)}`, until && `until ${show(until, until.exact ? to : to - 1)}`].filter(Boolean).join(' ');
  return { from, to, label };
}

export const STATUS_ORDER = { running: 0, paused: 1, idle: 2, finished: 3 };

/** Shared by report / export / delete. */
export function select(ctx, pattern, { byStart = false } = {}) {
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

export function statusCounts(tasks) {
  const counts = {};
  for (const t of tasks) counts[T.statusOf(t)] = (counts[T.statusOf(t)] ?? 0) + 1;
  return T.STATUSES.filter((s) => counts[s]).map((s) => `${statusIcon(s)} ${counts[s]} ${s}`);
}

export function money(amount, cfg) {
  return `${cfg.currency}${amount.toFixed(2)}`;
}

// ───────────────────────── deadlines ─────────────────────────

/**
 * How many tasks the forecast assumes you work on at once: the parallel setting,
 * or with "auto" the number of timers running right now (at least 1). With one
 * running timer at a time (or exclusive on) "auto" is one after another.
 */
export function lanes(db) {
  const p = db.config.parallel;
  if (p !== 'auto') return Math.max(1, Number(p) || 1);
  return Math.max(1, Object.values(db.tasks).filter((t) => T.statusOf(t) === T.RUNNING).length);
}

/** Deadline forecast for every task (see T.forecast), counting only work hours if set. */
export function plan(ctx) {
  const { db, now } = ctx;
  return T.forecast(Object.values(db.tasks), now, (a, b) => workTime(a, b, db.config.workHours), (t) => targetMs(t, db.config), { lanes: lanes(db) });
}

/** The forecast's assumption, for messages: "one at a time", "4 at once". */
export const lanesText = (n) => (n > 1 ? `${n} at once` : 'one at a time');

export const hasPlan = (t, cfg) => Boolean(t.due || targetMs(t, cfg));

/** What is still missing to reach the task's target: "2h 50m", "✔ reached", or — without a target. */
export function missingText(task, ctx, { plain = false } = {}) {
  const goal = targetMs(task, ctx.db.config);
  if (!goal) return plain ? '—' : c.dim('—');
  const left = goal - T.totalMs(task, ctx.now);
  const own = task.estimate && task.estimate !== thresholdMs(ctx.db.config) ? ` of ${formatSpan(goal).replace(/ 00[hm]$/, '')}` : '';
  if (left <= 0) return plain ? `✔ reached${own}` : c.green('✔ reached') + c.dim(own);
  return plain ? `${short(left)}${own}` : short(left) + c.dim(own);
}

/** The verdict: "✔ fits", "⚑ won't fit (1h short)", "⚑ won't fit: tasks due first need 6h", "⚑ overdue 2h"… */
export function forecastText(f, { plain = false } = {}) {
  const paint = (fn, s) => (plain ? s : fn(s));
  switch (f.state) {
    case 'on-track':
      return paint(c.green, '✔ fits');
    case 'open':
      return paint(c.dim, 'no target');
    case 'at-risk':
      // It would fit on its own: the tasks due before it are what take the time,
      // given how many tasks the forecast works at once — say which.
      if (f.before > 0 && f.available - (f.remaining ?? 0) >= 0) {
        return paint(c.red, `⚑ won't fit: tasks due first need ${formatSpan(f.before)} (${lanesText(f.lanes)})`);
      }
      return paint(c.red, `⚑ won't fit (${formatSpan(-f.slack)} short${f.before > 0 ? `, ${lanesText(f.lanes)}` : ''})`);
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
export function leftText(f, { plain = false } = {}) {
  if (!f || f.available == null || f.state === 'overdue') return plain ? '—' : c.dim('—');
  return formatSpan(f.available);
}

/** One line with the numbers behind a verdict: "9h 00m missing · 20h 00m left · ✔ fits". */
export function planSummary(f) {
  const parts = [];
  if (f.target != null && f.due != null && !['on-time', 'late'].includes(f.state)) {
    parts.push(f.remaining ? `${short(f.remaining)} missing` : 'target reached');
  }
  if (f.available != null && f.state !== 'overdue') parts.push(`${formatSpan(f.available)} left`);
  const verdict = forecastText(f);
  return parts.length ? `${c.dim(parts.join(' · ') + ' ·')} ${verdict}` : verdict;
}

/** The ⚑ note for footers: how many unfinished tasks will miss (or missed) their deadline. */
export function behindNote(forecasts) {
  const n = [...forecasts.values()].filter((f) => T.BEHIND.includes(f.state)).length;
  return n ? `⚑ ${n} deadline${n === 1 ? '' : 's'} at risk` : '';
}

export function planNotes(forecasts, cfg) {
  const behind = behindNote(forecasts);
  const all = [...forecasts.values()];
  const n = all[0]?.lanes ?? 1;
  // Say how the forecast schedules work when it matters: several lanes, or tasks queued behind others.
  const queued = all.some((f) => f.state === 'at-risk' && f.before > 0);
  let assumption;
  // Lanes only change anything when two or more deadlines are still ahead.
  const ahead = all.filter((f) => ['on-track', 'at-risk', 'open'].includes(f.state)).length;
  if (ahead < 2) assumption = '';
  else if (n > 1) assumption = `Forecast works ${n} tasks at once${cfg.parallel === 'auto' ? ' (the timers running now)' : ''}`;
  else if (queued) assumption = `Forecast works one task at a time${cfg.parallel === 'auto' ? '' : ' (parallel 1)'} · several at once? tmr config parallel 2`;
  return [behind && c.red(behind), assumption && c.dim(assumption), cfg.workHours && c.dim(`Left counts ${cfg.workHours} each day`)].filter(Boolean);
}

/** Apply --due / --estimate given to new or start. */
export function applyPlanOptions(ctx, task) {
  const { values, now, db } = ctx;
  if (values.due) task.due = new Date(parseDue(values.due, now, db.config.dateFormat)).toISOString();
  const goal = values.target ?? values.estimate;
  if (goal) task.estimate = parseEstimate(goal);
}

export function parseEstimate(text) {
  const est = parseDuration(text);
  if (est <= 0) throw new InputError('The target must be greater than zero');
  return est;
}

export function planLine(ctx, task) {
  const f = plan(ctx).get(task);
  const text = f && planSummary(f);
  return text ? `  ${c.dim('Forecast:')} ${text}` : '';
}

/** Print the forecast line when there is one. */
export function showPlan(ctx, task) {
  const line = planLine(ctx, task);
  if (line) ok(line);
}

// ───────────────────────── views ─────────────────────────

/**
 * A moment for a table cell, always with the date ("04/12 00:01") so rows read
 * the same across midnight; "—" when there is none (dimmed in the terminal).
 */
export function stamp(t, cfg, { plain = false } = {}) {
  if (t == null) return plain ? '—' : c.dim('—');
  return `${formatDate(t, cfg.dateFormat)} ${formatTime(t)}`;
}

/** Hourly rate and rounding for report/export: flags win over the config. */
export function billing(values, cfg) {
  const rate = values.rate != null ? Number(values.rate) : Number(cfg.rate) || 0;
  if (Number.isNaN(rate) || rate < 0) throw new InputError(`Invalid rate "${values.rate}"`);
  const roundSpec = values.round ?? cfg.round;
  const round = roundSpec ? parseDuration(roundSpec) : 0;
  return { rate, round };
}

/**
 * The part of a live view's text that fits the window, starting at line `top`
 * (null: follow the bottom). Lines wider than the window are cut, since they would
 * wrap. Returns the lines, the top actually used, and the largest top possible.
 */
export function viewport(text, { cols = 0, rows = 0, top = null } = {}) {
  let lines = text.split('\n');
  if (cols) lines = lines.map((l) => clip(l, cols));
  if (!rows || lines.length <= rows) return { lines, top: 0, max: 0, total: lines.length };
  const max = lines.length - rows;
  const at = top == null ? max : Math.max(0, Math.min(top, max));
  return { lines: lines.slice(at, at + rows), top: at, max, total: lines.length };
}

/**
 * What a key (or mouse wheel) does to the scroll position of a live view.
 * Returns { top } (null = follow the bottom again), { quit: true }, or null to ignore.
 */
export function scrollKey(input, { top, max, page }) {
  const at = top ?? max;
  const to = (n) => ({ top: n >= max ? null : Math.max(0, n) });
  const wheel = /\x1b\[<(\d+);\d+;\d+[Mm]/.exec(input);
  if (wheel) return wheel[1] === '64' ? to(at - 3) : wheel[1] === '65' ? to(at + 3) : null;
  switch (input) {
    case 'q':
    case 'Q':
    case '\x03': // Ctrl+C: the terminal sends it as a key in raw mode
      return { quit: true };
    case '\x1b[A':
    case '\x1bOA':
    case 'k':
      return to(at - 1);
    case '\x1b[B':
    case '\x1bOB':
    case 'j':
      return to(at + 1);
    case '\x1b[5~':
    case 'b':
      return to(at - page);
    case '\x1b[6~':
    case ' ':
      return to(at + page);
    case '\x1b[H':
    case '\x1b[1~':
    case '\x1bOH':
    case 'g':
      return to(0);
    case '\x1b[F':
    case '\x1b[4~':
    case '\x1bOF':
    case 'G':
      return { top: null };
    default:
      return null;
  }
}

/**
 * Live view: redraw render(ctx) every second until Ctrl+C or q, reloading the data
 * each time so changes made from other terminals show up. The first frame is
 * rendered before anything else, so bad input (an unknown task) fails normally.
 * It draws on the terminal's alternate screen (like top or less), so redraws never
 * pile up in the scrollback. A view taller than the window scrolls (keys and mouse
 * wheel), following the bottom (summary, totals) until you scroll up. On quit, the
 * last frame is printed once.
 */
export async function watch(ctx, render) {
  const out = process.stdout;
  const input = process.stdin;
  let body = render(ctx);
  let top = null; // null: follow the bottom
  let shown = { top: 0, max: 0, total: 0 };
  const keys = Boolean(input.isTTY && input.setRawMode);
  out.write('\x1b[?1049h\x1b[?25l'); // alternate screen, hide cursor
  if (keys) out.write('\x1b[?1000h\x1b[?1006h'); // mouse wheel reports (SGR)
  let quitting = false;
  const restore = () => {
    if (quitting) return;
    quitting = true;
    if (keys) {
      out.write('\x1b[?1006l\x1b[?1000l');
      input.setRawMode(false);
    }
    out.write('\x1b[?25h\x1b[?1049l'); // cursor back, normal screen
    try {
      out.write(render(ctx) + '\n'); // the last frame, in full, once
    } catch {
      out.write(body + '\n');
    }
    process.exit(0);
  };
  process.on('SIGINT', restore);
  process.on('SIGTERM', restore);

  const draw = () => {
    const cols = termWidth();
    const rows = termHeight();
    const view = viewport(body + '\n', { cols, rows: rows ? rows - 1 : 0, top });
    shown = view;
    let hint = 'Watching · Ctrl+C to quit';
    if (view.max) {
      const where = `${view.top + 1}–${view.top + view.lines.length} of ${view.total}`;
      hint = `Watching · ${where} · ${top == null ? '↑↓ or wheel to scroll' : '↑↓ scroll · End follow'} · q quit`;
    }
    const lines = [...view.lines, c.dim(clip(`  ${hint}`, cols || Infinity))];
    // Home, each line clearing what was left of the last frame, then clear below; no
    // newline after the last line, so the screen never scrolls.
    out.write('\x1b[H' + lines.map((l) => l + '\x1b[K').join('\n') + '\x1b[J');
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
  if (keys) {
    input.setRawMode(true);
    input.setEncoding('utf8');
    input.on('data', (data) => {
      // One chunk can hold several keys or wheel events: handle each.
      for (const key of String(data).match(/\x1b\[<\d+;\d+;\d+[Mm]|\x1b\[\d*~|\x1b[[O][A-Za-z]|\x1b|[^\x1b]/g) ?? []) {
        const page = Math.max(1, (termHeight() || 2) - 2);
        const r = scrollKey(key, { top: top ?? shown.max, max: shown.max, page });
        if (!r) continue;
        if (r.quit) return restore();
        top = r.top;
        shown = viewport(body + '\n', { cols: termWidth(), rows: termHeight() ? termHeight() - 1 : 0, top });
      }
      draw();
    });
  }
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
