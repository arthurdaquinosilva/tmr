import * as T from '../tasks.js';
import { InputError, formatSpan, parseDue } from '../time.js';
import { c, flow, ok, pad, termWidth, width, wrapText } from '../ui.js';
import { behindNote, byStatus, forecastText, missingText, name, parseEstimate, parseStatuses, plan, planNotes, planSummary, requireTask, short, showPlan, stamp, targetMs, tid } from './shared.js';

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
      ok(flow([`  ${pad(c.dim(tid(t)), 4, 'right')}  ${pad(c.bold(t.key), w)}`, (f && planSummary(f)) || missingText(t, ctx)], { indent: 8 }));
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
  if (ctx.values.json) {
    const secs = (ms) => (ms == null ? null : Math.floor(ms / 1000));
    open.sort(([, a], [, b]) => (a.due ?? Infinity) - (b.due ?? Infinity));
    const rows = open.map(([t, f]) => ({
      id: tid(t),
      key: t.key,
      due: t.due,
      targetSeconds: secs(f.target),
      missingSeconds: secs(f.remaining),
      leftSeconds: secs(f.available),
      slackSeconds: secs(f.slack),
      forecast: f.state,
    }));
    return void process.stdout.write(JSON.stringify(rows, null, 2) + '\n');
  }
  if (!open.length) return void ok(c.dim('No deadlines or targets yet. Set one: tmr due <task> "05/12 18:00"  (or tmr due --all <when>)'));
  open.sort(([, a], [, b]) => (a.due ?? Infinity) - (b.due ?? Infinity));
  const w = Math.min(32, Math.max(...open.map(([t]) => width(t.key))));
  for (const [t, f] of open) {
    const due = f.due != null ? stamp(f.due, cfg) : c.dim('no deadline');
    const missing = f.target ? (f.remaining ? `${short(f.remaining)} missing` : c.green('✔ reached')) : c.dim('no target');
    const left = f.due != null ? (f.state === 'overdue' ? '' : `${formatSpan(f.available)} left`) : '';
    ok(flow([`  ${pad(c.dim(tid(t)), 4, 'right')}  ${pad(c.bold(t.key), w)}`, pad(due, 11), pad(missing, 16), pad(left, 13), f.due != null ? forecastText(f) : ''], { indent: 8 }));
  }
  const notes = planNotes(forecasts, cfg);
  if (notes.length) {
    const text = notes.join(c.dim(' · '));
    const room = termWidth() - 2;
    ok('\n' + (room > 10 ? wrapText(text, room) : [text]).map((l) => `  ${l}`).join('\n'));
  }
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
