import fs from 'node:fs';

import * as T from '../tasks.js';
import { InputError, formatDate, formatSpan, formatTime, roundUp, startOfDay } from '../time.js';
import { SEPARATOR, c, ok, statusBadge, table, termWidth, wrapText } from '../ui.js';
import { behindNote, billing, dur, durShown, forecastText, forgotten, hasPlan, isOver, leftText, missingText, money, plan, planNotes, requireTask, select, short, stamp, statusCounts, tagText, targetMs, tid, watch } from './shared.js';

export function report(ctx) {
  const by = ctx.values.by ?? 'task';
  if (!['task', 'tag'].includes(by)) throw new InputError(`Unknown --by "${by}". Use: task, tag`);
  const render = by === 'tag' ? renderByTag : renderReport;
  if (ctx.values.json) {
    if (ctx.values.watch) throw new InputError('Use --watch or --json, not both');
    if (by === 'tag') throw new InputError('--json lists tasks, each with its tags; use it without --by tag');
    return exportTasks({ ...ctx, values: { ...ctx.values, format: 'json' } });
  }
  if (ctx.values.watch) return watch(ctx, render);
  ok(render(ctx));
}

/** Filters in effect, for footers: "+clientA" · running/paused · today. */
function filterLabels(pattern, statuses, range) {
  return [
    pattern && pattern !== 'all' && (pattern.startsWith('+') ? pattern : `"${pattern}"`),
    statuses && statuses.join('/'),
    range && range.label,
  ].filter(Boolean);
}

/** One row per tag: how many tasks and how much time it has (tmr r --by tag, tmr tag). */
export function renderByTag(ctx) {
  const { db, now, values, positionals } = ctx;
  const cfg = db.config;
  const pattern = positionals[0];
  const { tasks, range, statuses } = select(ctx, pattern);
  const { rate, round } = billing(values, cfg);
  const filters = filterLabels(pattern, statuses, range);
  if (!tasks.length) return c.dim(`No tasks${filters.length ? ` matching ${filters.join(' · ')}` : ' yet. Start one with: tmr start <task> +tag'}`);

  const groups = new Map();
  let total = 0;
  for (const t of tasks) {
    const ms = roundUp(T.totalMs(t, now, range), round);
    total += ms;
    const keys = t.tags.length ? t.tags : [null];
    for (const tag of keys) {
      const id = tag?.toLowerCase() ?? null;
      const g = groups.get(id) ?? { tag, tasks: 0, running: 0, ms: 0 };
      g.tasks++;
      if (T.statusOf(t) === T.RUNNING) g.running++;
      g.ms += ms;
      groups.set(id, g);
    }
  }
  const list = [...groups.values()].sort((a, b) => Number(a.tag == null) - Number(b.tag == null) || b.ms - a.ms || a.tag.localeCompare(b.tag));
  /** @type {import('../ui.js').Column[]} */
  const columns = [
    { header: 'Tag', max: 40, flex: true, min: 8 },
    { header: 'Tasks', align: 'right' },
    { header: 'Running', align: 'right', drop: 3 },
    { header: 'Duration', align: 'right' },
    { header: 'Share', align: 'right', drop: 2 },
  ];
  if (rate) columns.push({ header: 'Amount', align: 'right', drop: 1 });
  const rows = list.map((g) => {
    const row = [
      g.tag == null ? c.dim('(no tag)') : c.cyan(`+${g.tag}`),
      String(g.tasks),
      g.running ? c.green(`● ${g.running}`) : c.dim('—'),
      g.running ? c.green(dur(g.ms)) : dur(g.ms),
      total ? `${Math.round((g.ms / total) * 100)}%` : c.dim('—'),
    ];
    if (rate) row.push(money((g.ms / 3_600_000) * rate, cfg));
    return row;
  });
  const multi = tasks.some((t) => t.tags.length > 1);
  let right = `${c.dim('Total')} ${c.bold(dur(total))}`;
  if (rate) right += `  ${c.dim('·')}  ${c.bold(money((total / 3_600_000) * rate, cfg))}`;
  const footer = [[`${tasks.length} task${tasks.length === 1 ? '' : 's'} · ${(n => `${n} tag${n === 1 ? '' : 's'}`)(list.filter((g) => g.tag != null).length)}`, right]];
  const notes = [
    filters.length && `${c.dim('Filter:')} ${filters.join(c.dim(' · '))}`,
    multi && c.dim('a task with several tags counts in each, the total counts it once'),
    round && c.dim(`each task rounded up to ${short(round)}`),
  ].filter(Boolean);
  if (notes.length) footer.push([notes.join(c.dim(' · ')), '']);
  return table({ columns, rows, footer });
}

function renderReport(ctx) {
  const { db, now, values, positionals } = ctx;
  const cfg = db.config;
  const pattern = positionals[0];
  const { tasks, range, statuses } = select(ctx, pattern);

  const { rate, round } = billing(values, cfg);

  const filters = filterLabels(pattern, statuses, range);

  if (!tasks.length) {
    return c.dim(`No tasks${filters.length ? ` matching ${filters.join(' · ')}` : ' yet. Start one with: tmr start <task>'}`);
  }

  const tagged = tasks.some((t) => t.tags.length);
  // On a narrow terminal, columns go in `drop` order (highest first); Status shrinks to its icon.
  /** @type {import('../ui.js').Column[]} */
  const columns = [
    { header: 'ID', align: 'right' },
    { header: 'Status', compact: { at: 8, header: '', cell: (v) => v.replace(/ \w+/, '') } },
    { header: 'Task', max: 32, flex: true, min: 12 },
    { header: 'Description', max: 40, flex: true, min: 16, drop: 7 },
    // Tags wrap between tags, never inside one: the column is at least as wide as the longest.
    ...(tagged ? [{ header: 'Tags', max: 30, flex: true, min: Math.min(30, Math.max(6, ...tasks.flatMap((t) => t.tags.map((g) => g.length + 1)))), drop: 7.5 }] : []),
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
  /** @type {any[]} */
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
      ...(tagged ? [tagText(t) || c.dim('—')] : []),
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
    ...(() => {
      const n = forgotten(ctx).filter(({ task }) => tasks.includes(task)).length;
      return n ? [c.yellow(`⚠ ${n} timer${n === 1 ? '' : 's'} running over ${cfg.warnAfter} without a pause (tmr st)`)] : [];
    })(),
  ].filter(Boolean);
  if (notes.length) footer.push([notes.join(c.dim(' · ')), '']);

  return table({ columns, rows, footer });
}

export function log(ctx) {
  if (ctx.values.json) {
    if (ctx.values.watch) throw new InputError('Use --watch or --json, not both');
    return void process.stdout.write(JSON.stringify(logJson(ctx), null, 2) + '\n');
  }
  if (ctx.values.watch) return watch(ctx, renderLog);
  ok(renderLog(ctx));
}

function logJson(ctx) {
  const { db, now } = ctx;
  const task = requireTask(db, ctx.positionals[0]);
  const secs = (ms) => Math.floor(ms / 1000);
  return {
    id: tid(task),
    key: task.key,
    status: T.statusOf(task),
    description: task.description,
    tags: [...task.tags],
    createdAt: task.createdAt,
    finishedAt: task.finishedAt,
    due: task.due,
    sessions: task.sessions.map((s, i) => ({ ref: String(i + 1), start: s.start, end: s.end ?? null, seconds: secs(T.sessionMs(s, now)) })),
    adjustments: task.adjustments.map((a, i) => ({ ref: `a${i + 1}`, at: a.at, seconds: secs(a.ms), note: a.note })),
    totalSeconds: secs(T.totalMs(task, now)),
  };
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
    ...task.adjustments.map((a, i) => ({ t: new Date(a.at).getTime(), kind: 'adjust', a, i })),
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
    return [c.dim(`a${e.i + 1}`), formatDate(e.t, cfg.dateFormat), c.dim('—'), c.dim('—'), `${sign}${dur(Math.abs(a.ms))}`, a.note || c.dim(a.ms >= 0 ? 'added' : 'subtracted')];
  });

  const hasNotes = rows.some((r) => r[5]);
  /** @type {import('../ui.js').Column[]} */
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
      tags: [...t.tags],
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
    const head = ['task', 'status', 'description', 'first_activity', 'last_activity', 'seconds', 'duration', 'id', 'first_start', 'last_pause', 'due', 'estimate_seconds', 'forecast', 'target_seconds', 'missing_seconds', 'tags'];
    if (bill.rate) head.push('amount');
    text = [
      head.join(','),
      ...rows.map((r) =>
        [r.key, r.status, r.description, r.firstActivity, r.lastActivity, r.seconds, r.duration, r.id, r.firstStart ?? '', r.lastPause ?? '', r.due ?? '', r.estimateSeconds ?? '', r.forecast ?? '', r.targetSeconds ?? '', r.remainingSeconds ?? '', r.tags.map((g) => `+${g}`).join(' '), ...(bill.rate ? [r.amount.toFixed(2)] : [])]
          .map(esc)
          .join(','),
      ),
    ].join('\n');
  } else if (format === 'md' || format === 'markdown') {
    const esc = (s) => String(s).replace(/\|/g, '\\|');
    const total = rows.reduce((s, r) => s + r.seconds * 1000, 0);
    const cfg = db.config;
    const tagged = tasks.some((t) => t.tags.length);
    const head = ['ID', 'Status', 'Task', 'Description', ...(tagged ? ['Tags'] : []), 'First start', 'Last pause', 'Duration'];
    const align = ['---:', '---', '---', '---', ...(tagged ? ['---'] : []), ':---:', ':---:', '---:'];
    if (bill.rate) head.push('Amount'), align.push('---:');
    const targeted = tasks.some((t) => targetMs(t, cfg));
    const dated = tasks.some((t) => t.due);
    const forecasts = dated ? plan(ctx) : new Map();
    if (targeted) head.push('Missing'), align.push('---:');
    if (dated) head.push('Due', 'Left', 'Forecast'), align.push(':---:', '---:', '---');
    const line = (cells) => `| ${cells.join(' | ')} |`;
    const totalRow = ['', '', '', '', ...(tagged ? [''] : []), '', '**Total**', `**${dur(total)}**`];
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
          ...(tagged ? [esc(tagText(tasks[i], { plain: true }) || '—')] : []),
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
