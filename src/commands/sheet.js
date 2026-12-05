import fs from 'node:fs';

import * as T from '../tasks.js';
import { InputError, addDays, formatDate, parseDay, startOfDay } from '../time.js';
import { SEPARATOR, c, ok, table } from '../ui.js';
import { billing, money, parseRange, select, tagText, tid, watch } from './shared.js';

const WEEKDAY = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
/** Above this many days, the sheet has one column per week instead of per day. */
const MAX_DAY_COLUMNS = 14;

/** "2:30" — hours and minutes, the usual timesheet cell. */
export const hm = (ms) => {
  const min = Math.floor(ms / 60_000);
  return `${Math.floor(min / 60)}:${String(min % 60).padStart(2, '0')}`;
};

/**
 * The columns of the sheet: whole days (or weeks) from the range's first day to
 * its last, each { start, end, label } clipped to the range.
 */
function buckets(range, now, cfg, tasks) {
  let from = range.from;
  if (from == null) from = Math.min(now, ...tasks.map((t) => T.firstActivity(t)));
  const to = range.to ?? now;
  const days = [];
  for (let d = startOfDay(from); d < to; d = addDays(d, 1)) days.push(d);
  if (!days.length) days.push(startOfDay(from));
  const clip = (a, b) => ({ start: Math.max(a, from), end: Math.min(b, to) });

  if (days.length <= MAX_DAY_COLUMNS) {
    return {
      unit: 'day',
      list: days.map((d) => {
        const wd = new Date(d).getDay();
        const short = `${WEEKDAY[wd].slice(0, 2)} ${String(new Date(d).getDate()).padStart(2, '0')}`;
        return { ...clip(d, addDays(d, 1)), day: d, weekend: wd === 0 || wd === 6, label: `${WEEKDAY[wd]} ${formatDate(d, cfg.dateFormat)}`, short };
      }),
    };
  }
  // One column per week, starting on Monday.
  const weeks = [];
  for (let w = parseDay('week', from); w < to; w = addDays(w, 7)) {
    const first = formatDate(Math.max(w, startOfDay(from)), cfg.dateFormat);
    weeks.push({ ...clip(w, addDays(w, 7)), day: w, weekend: false, label: `wk ${first}`, short: first });
  }
  return { unit: 'week', list: weeks };
}

/** Rows (tasks, or tags with --by tag) × buckets, in ms. */
function sheetData(ctx) {
  const { db, now, values, positionals } = ctx;
  const cfg = db.config;
  const by = values.by ?? 'task';
  if (!['task', 'tag'].includes(by)) throw new InputError(`Unknown --by "${by}". Use: task, tag`);
  // A timesheet is about a period: this week unless a range is given.
  const hasRange = ['today', 'week', 'month', 'last', 'since', 'until'].some((k) => values[k]);
  const sctx = hasRange ? ctx : { ...ctx, values: { ...values, week: true } };
  const range = parseRange(sctx.values, now, cfg);
  const { tasks } = select({ ...sctx, values: { ...sctx.values, sort: values.sort ?? 'name' } }, positionals[0]);
  const { list, unit } = buckets(range, now, cfg, tasks);

  const cells = (t) => list.map((b) => (b.end > b.start ? T.totalMs(t, now, { from: b.start, to: b.end }) : 0));
  let rows;
  if (by === 'task') {
    rows = tasks.map((t) => ({ task: t, label: t.key, cells: cells(t) }));
  } else {
    const groups = new Map();
    for (const t of tasks) {
      const tc = cells(t);
      for (const tag of t.tags.length ? t.tags : [null]) {
        const id = tag?.toLowerCase() ?? null;
        const g = groups.get(id) ?? { tag, label: tag == null ? '(no tag)' : `+${tag}`, cells: list.map(() => 0) };
        tc.forEach((ms, i) => (g.cells[i] += ms));
        groups.set(id, g);
      }
    }
    rows = [...groups.values()].sort((a, b) => Number(a.tag == null) - Number(b.tag == null) || a.label.localeCompare(b.label));
  }
  for (const r of rows) r.total = r.cells.reduce((a, b) => a + b, 0);
  rows = rows.filter((r) => r.total !== 0);
  // Totals count each task once, even when it shows under several tags.
  const totals = list.map((_, i) => tasks.reduce((s, t) => s + (cells(t)[i] ?? 0), 0));
  // Weekends only show when someone worked them.
  const keep = list.map((b, i) => !b.weekend || totals[i] !== 0 || rows.some((r) => r.cells[i] !== 0));
  const pick = (arr) => arr.filter((_, i) => keep[i]);
  return {
    by,
    unit,
    range,
    tasks,
    list: pick(list),
    rows: rows.map((r) => ({ ...r, cells: pick(r.cells) })),
    totals: pick(totals),
    total: totals.reduce((a, b) => a + b, 0),
  };
}

function renderSheet(ctx) {
  const cfg = ctx.db.config;
  const s = sheetData(ctx);
  const { rate } = billing(ctx.values, cfg);
  const label = s.range?.label ?? 'this week';
  if (!s.rows.length) return c.dim(`No time tracked ${label}${ctx.positionals[0] ? ` matching "${ctx.positionals[0]}"` : ''}.`);

  const cell = (ms) => (ms ? hm(ms) : c.dim('·'));
  /** @type {import('../ui.js').Column[]} */
  const columns = [
    { header: s.by === 'tag' ? 'Tag' : 'Task', max: 32, flex: true, min: 8 },
    // When space is short: headers shrink to "Mo 30", then empty days go first.
    ...s.list.map((b, i) => ({
      header: b.label,
      align: /** @type {const} */ ('right'),
      compact: { at: 9, header: b.short, cell: (v) => v },
      // Empty days go first; days with hours only when nothing else fits, oldest first (they move under each row).
      drop: s.totals[i] ? 1 + (s.list.length - i) / 100 : 5,
    })),
    { header: 'Total', align: 'right' },
  ];
  if (rate) columns.push({ header: 'Amount', align: 'right', drop: 1 });
  const rows = s.rows.map((r) => {
    const name = s.by === 'tag' ? (r.tag == null ? c.dim(r.label) : c.cyan(r.label)) : `${r.label} ${c.dim(tid(r.task))}`;
    const row = [name, ...r.cells.map(cell), c.bold(hm(r.total))];
    if (rate) row.push(money((r.total / 3_600_000) * rate, cfg));
    return row;
  });
  const totalRow = [c.bold('Total'), ...s.totals.map((ms) => (ms ? c.bold(hm(ms)) : c.dim('·'))), c.bold(hm(s.total))];
  if (rate) totalRow.push(c.bold(money((s.total / 3_600_000) * rate, cfg)));

  const notes = [
    c.dim(label),
    s.unit === 'week' && c.dim('one column per week'),
    s.by === 'tag' && s.tasks.some((t) => t.tags.length > 1) && c.dim('a task with several tags counts in each; totals count it once'),
    rate && c.dim(`${money(rate, cfg)}/h`),
  ].filter(Boolean);
  // Wrapping a long task name beats moving days with hours out of the grid.
  return table({ columns, rows: [...rows, SEPARATOR, totalRow], footer: [[notes.join(c.dim(' · ')), '']], wrapAt: 3 });
}

function sheetText(ctx, format) {
  const s = sheetData(ctx);
  const cfg = ctx.db.config;
  const iso = (t) => formatDate(t, 'iso', { year: true });
  const hours = (ms) => (ms / 3_600_000).toFixed(2);
  if (format === 'json') {
    return JSON.stringify(
      {
        from: s.list.length ? new Date(s.list[0].start).toISOString() : null,
        to: s.list.length ? new Date(s.list.at(-1).end).toISOString() : null,
        unit: s.unit,
        columns: s.list.map((b) => iso(b.day)),
        rows: s.rows.map((r) => ({
          ...(s.by === 'tag' ? { tag: r.tag } : { id: tid(r.task), key: r.task.key, tags: [...r.task.tags] }),
          seconds: r.cells.map((ms) => Math.floor(ms / 1000)),
          totalSeconds: Math.floor(r.total / 1000),
        })),
        totals: { seconds: s.totals.map((ms) => Math.floor(ms / 1000)), totalSeconds: Math.floor(s.total / 1000) },
      },
      null,
      2,
    );
  }
  if (format === 'csv') {
    const esc = (v) => (/[",\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : String(v));
    const head = s.by === 'tag' ? ['tag'] : ['task', 'id', 'tags'];
    const lead = (r) => (s.by === 'tag' ? [r.tag ?? ''] : [r.task.key, tid(r.task), tagText(r.task, { plain: true })]);
    return [
      [...head, ...s.list.map((b) => iso(b.day)), 'total_hours'].join(','),
      ...s.rows.map((r) => [...lead(r), ...r.cells.map(hours), hours(r.total)].map(esc).join(',')),
    ].join('\n');
  }
  if (format === 'md' || format === 'markdown') {
    const line = (cells) => `| ${cells.join(' | ')} |`;
    const esc = (x) => String(x).replace(/\|/g, '\\|');
    const cell = (ms) => (ms ? hm(ms) : '·');
    return [
      line([s.by === 'tag' ? 'Tag' : 'Task', ...s.list.map((b) => b.label), 'Total']),
      line(['---', ...s.list.map(() => '---:'), '---:']),
      ...s.rows.map((r) => line([esc(r.label), ...r.cells.map(cell), `**${hm(r.total)}**`])),
      line(['**Total**', ...s.totals.map((ms) => `**${cell(ms)}**`), `**${hm(s.total)}**`]),
      '',
      `_${s.range?.label ?? 'this week'}${cfg.dateFormat ? '' : ''}_`,
    ].join('\n');
  }
  throw new InputError(`Unknown format "${format}". Use: json, csv, md`);
}

/** Tasks × days (or weeks): where the time went over a period. */
export function sheet(ctx) {
  const { values } = ctx;
  if (values.format || values.json) {
    if (values.watch) throw new InputError('Use --watch or --format, not both');
    const text = sheetText(ctx, values.json ? 'json' : values.format.toLowerCase());
    if (values.output) {
      fs.writeFileSync(values.output, text + '\n');
      ok(`${c.green('✔')} Wrote the timesheet to ${values.output}`);
    } else process.stdout.write(text + '\n');
    return;
  }
  if (values.output) throw new InputError('--output needs --format (json, csv or md)');
  if (values.watch) return watch(ctx, renderSheet);
  ok(renderSheet(ctx));
}
