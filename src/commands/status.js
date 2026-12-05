import * as T from '../tasks.js';
import { InputError, formatAgo, formatClock, startOfDay } from '../time.js';
import { c, flow, ok, pad, statusBadge, statusIcon, termWidth, truncate, width, wrapText } from '../ui.js';
import { STATUS_ORDER, behindNote, byStatus, clockOrDate, dur, durShown, forgottenLines, isOver, plan, planSummary, stamp, tagText, tid, watch } from './shared.js';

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
    if (!Object.keys(ctx.db.tasks).length) {
      return [
        `  ${c.bold('Welcome to tmr.')} Nothing tracked yet. To begin:`,
        '',
        `    ${c.cyan('tmr start "Write report"')}   ${c.dim('start a timer (a new task, or resume one)')}`,
        `    ${c.cyan('tmr pause')} / ${c.cyan('tmr up')}         ${c.dim('pause, then resume where you were')}`,
        `    ${c.cyan('tmr st -w')}                  ${c.dim('watch the clocks tick')}`,
        `    ${c.cyan('tmr r')}                      ${c.dim('report of every task')}`,
        `    ${c.cyan('tmr help')}                   ${c.dim('every command')}`,
      ].join('\n');
    }
    lines.push(c.dim('  Nothing running or paused. Start something: ') + 'tmr start <task>');
  } else {
    const nameW = Math.min(32, Math.max(...tasks.map((t) => width(t.key))));
    const idW = Math.max(...tasks.map((t) => tid(t).length));
    for (const t of tasks) {
      const st = T.statusOf(t);
      let detail;
      if (st === T.RUNNING) {
        const s = T.openSession(t);
        detail = c.green(`▶ ${formatClock(T.sessionMs(s, now))}`) + c.dim(` since ${clockOrDate(new Date(s.start).getTime(), ctx)}`);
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
            pad(detail, 30),
            durShown(T.totalMs(t, now), ctx.db.config, { task: t }),
            due,
            tagText(t),
            desc,
          ],
          { indent: idW + 4 },
        ),
      );
    }
  }
  const today = todayStats(ctx);
  lines.push('');
  for (const l of forgottenLines(ctx)) lines.push(...wrapText(`  ${l}`, termWidth()));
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
        tags: [...t.tags],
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
