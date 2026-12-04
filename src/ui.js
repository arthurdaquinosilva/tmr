// Terminal output helpers: colors, width-aware padding and a box table.

let enabled = false;

export function setColor(mode = 'auto') {
  if (mode === 'always') enabled = true;
  else if (mode === 'never') enabled = false;
  else if (process.env.NO_COLOR) enabled = false;
  else if (process.env.FORCE_COLOR !== undefined) enabled = process.env.FORCE_COLOR !== '0' && process.env.FORCE_COLOR !== 'false';
  else enabled = Boolean(process.stdout.isTTY);
}

const wrap = (open, close) => (s) => (enabled ? `\x1b[${open}m${s}\x1b[${close}m` : String(s));
export const c = {
  bold: wrap(1, 22),
  dim: wrap(2, 22),
  red: wrap(31, 39),
  green: wrap(32, 39),
  yellow: wrap(33, 39),
  blue: wrap(34, 39),
  magenta: wrap(35, 39),
  cyan: wrap(36, 39),
  gray: wrap(90, 39),
};

const ANSI = /\x1b\[[0-9;]*m/g;
export const strip = (s) => String(s).replace(ANSI, '');

function charWidth(ch) {
  const cp = ch.codePointAt(0);
  if (cp === 0x200d || (cp >= 0xfe00 && cp <= 0xfe0f) || (cp >= 0x300 && cp <= 0x36f)) return 0;
  if (
    (cp >= 0x1100 && cp <= 0x115f) ||
    (cp >= 0x2e80 && cp <= 0xa4cf) ||
    (cp >= 0xac00 && cp <= 0xd7a3) ||
    (cp >= 0xf900 && cp <= 0xfaff) ||
    (cp >= 0xff00 && cp <= 0xff60) ||
    (cp >= 0x1f300 && cp <= 0x1faff)
  )
    return 2;
  return 1;
}

export function width(s) {
  let w = 0;
  for (const ch of strip(s)) w += charWidth(ch);
  return w;
}

export function truncate(s, max) {
  if (width(s) <= max) return s;
  let out = '';
  let w = 0;
  for (const ch of strip(s)) {
    const cw = charWidth(ch);
    if (w + cw > max - 1) break;
    out += ch;
    w += cw;
  }
  return out + '…';
}

export function pad(s, w, align = 'left') {
  const gap = Math.max(0, w - width(s));
  if (align === 'right') return ' '.repeat(gap) + s;
  if (align === 'center') return ' '.repeat(Math.floor(gap / 2)) + s + ' '.repeat(Math.ceil(gap / 2));
  return s + ' '.repeat(gap);
}

export const STATUS_STYLE = {
  running: { icon: '●', color: 'green' },
  paused: { icon: '‖', color: 'yellow' },
  idle: { icon: '○', color: 'gray' },
  finished: { icon: '✔', color: 'blue' },
};

export const statusIcon = (st) => c[STATUS_STYLE[st].color](STATUS_STYLE[st].icon);
export const statusBadge = (st) => c[STATUS_STYLE[st].color](`${STATUS_STYLE[st].icon} ${st}`);

export const ok = (msg) => console.log(msg);
export const warn = (msg) => console.error(`${c.yellow('!')} ${msg}`);
export const fail = (msg) => console.error(`${c.red('✖')} ${msg}`);

/**
 * Box table.
 *   columns: [{ header, align?, max?, flex? }]  flex columns shrink to fit the terminal
 *   rows:    string[][]
 *   footer:  [left, right][]  full-width lines under the rows
 */
/** Put this in a table's rows to draw a separator line there. */
export const SEPARATOR = Symbol('separator');

export function table({ columns, rows: allRows, footer = [] }) {
  const rows = allRows.filter((r) => r !== SEPARATOR);
  const n = columns.length;
  const w = columns.map((col, i) => {
    const natural = Math.max(width(col.header), ...rows.map((r) => width(r[i] ?? '')));
    return col.max ? Math.min(natural, col.max) : natural;
  });

  // Fit the terminal by shrinking flex columns.
  const term = process.stdout.isTTY ? process.stdout.columns : 0;
  const total = () => w.reduce((a, b) => a + b, 0) + 3 * n + 1;
  if (term) {
    for (let i = n - 1; i >= 0 && total() > term; i--) {
      if (!columns[i].flex) continue;
      w[i] = Math.max(columns[i].min ?? 8, w[i] - (total() - term));
    }
  }

  // Make room for the footer if needed.
  const inner = () => total() - 2;
  const need = Math.max(0, ...footer.map(([l, r]) => width(l) + width(r) + 4));
  if (need > inner()) {
    const i = Math.max(0, columns.findIndex((col) => col.flex));
    w[i] += need - inner();
  }

  const b = c.gray;
  const line = (l, fill, mid, r) => b(l + w.map((x) => fill.repeat(x + 2)).join(mid) + r);
  const row = (cells, style = (s) => s) =>
    b('║') +
    cells
      .map((cell, i) => {
        const text = width(cell) > w[i] ? truncate(cell, w[i]) : cell;
        return ' ' + pad(style(text), w[i], columns[i].align) + ' ';
      })
      .join(b('│')) +
    b('║');

  const out = [line('╔', '═', '╤', '╗'), row(columns.map((col) => col.header), c.bold), line('╟', '─', '┼', '╢')];
  for (const r of allRows) out.push(r === SEPARATOR ? line('╟', '─', '┼', '╢') : row(r));
  if (footer.length) {
    out.push(line('╟', '─', '┴', '╢'));
    for (const [l, r] of footer) {
      const gap = inner() - 2 - width(l) - width(r);
      out.push(b('║') + ' ' + l + ' '.repeat(Math.max(1, gap)) + r + ' ' + b('║'));
    }
    out.push(b('╚' + '═'.repeat(inner()) + '╝'));
  } else {
    out.push(line('╚', '═', '╧', '╝'));
  }
  return out.join('\n');
}
