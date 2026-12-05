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

/** Columns of the terminal we draw into (0 = unknown: don't fit). COLUMNS overrides, e.g. for pipes. */
export function termWidth() {
  const env = Number(process.env.COLUMNS);
  if (env > 0) return env;
  return process.stdout.isTTY ? process.stdout.columns || 0 : 0;
}

const ANSI_TOKEN = /\x1b\[[0-9;]*m/y;

/** Split s into visible chars and escape codes, in order. */
function tokens(s) {
  const out = [];
  const str = String(s);
  for (let i = 0; i < str.length; ) {
    ANSI_TOKEN.lastIndex = i;
    const m = ANSI_TOKEN.exec(str);
    if (m) {
      out.push({ esc: m[0] });
      i += m[0].length;
    } else {
      const ch = String.fromCodePoint(str.codePointAt(i));
      out.push({ ch, w: charWidth(ch) });
      i += ch.length;
    }
  }
  return out;
}

/** Cut a (possibly colored) line to max columns, ending in "…". Colors are kept. */
export function clip(s, max) {
  if (!max || width(s) <= max) return s;
  let out = '';
  let w = 0;
  let cut = false;
  for (const t of tokens(s)) {
    if (t.esc) out += t.esc;
    else if (!cut && w + t.w <= max - 1) {
      out += t.ch;
      w += t.w;
    } else cut = true;
  }
  return out.replace(/(\x1b\[[0-9;]*m)*$/, '') + '…' + (enabled ? '\x1b[0m' : '');
}

/**
 * Word-wrap a (possibly colored) line to max columns. Each new line replays the
 * escape codes seen so far, so colors carry over the break.
 */
export function wrapText(s, max) {
  if (!max || width(s) <= max) return [s];
  const words = String(s).split(' ');
  const lines = [];
  let line = '';
  let seen = '';
  for (const word of words) {
    if (width(word) > max) {
      // A single word longer than a line: cut it rather than overflow.
      if (width(line)) lines.push(line + (enabled ? '\x1b[0m' : ''));
      lines.push(seen + clip(word, max));
      for (const t of tokens(word)) if (t.esc) seen += t.esc;
      line = seen;
      continue;
    }
    const candidate = width(line) ? `${line} ${word}` : line + word;
    if (width(candidate) > max && width(line)) {
      lines.push(line + (enabled ? '\x1b[0m' : ''));
      line = seen + word;
    } else line = candidate;
    for (const t of tokens(word)) if (t.esc) seen += t.esc;
  }
  lines.push(line);
  return lines;
}

/**
 * Box table.
 *   columns: [{ header, align?, max?, flex?, min?, drop?, compact? }]
 *     flex     the column shrinks (truncating its cells) to fit the terminal
 *     drop     priority for hiding the column when it still doesn't fit (higher goes first)
 *     compact  { at, header, cell } a narrower form, used at priority `at` before hiding anything lower
 *   rows:    string[][]  (SEPARATOR draws a line)
 *   footer:  [left, right][]  full-width lines under the rows
 */
/**
 * @typedef {object} Column
 * @property {string} header
 * @property {'left' | 'right' | 'center'} [align]
 * @property {number} [max]      widest the column gets
 * @property {boolean} [flex]    shrinks (truncating its cells) to fit the terminal
 * @property {number} [min]      narrowest a flex column gets before columns are hidden
 * @property {number} [drop]     priority for hiding the column (higher goes first)
 * @property {{ at: number, header?: string, cell: (v: string) => string }} [compact]  narrower form
 */

/** Put this in a table's rows to draw a separator line there. */
export const SEPARATOR = Symbol('separator');

export function table({ columns: allColumns, rows: allRows, footer: allFooter = [] }) {
  let columns = allColumns.map((col, i) => ({ ...col, i }));
  const rows = allRows.filter((r) => r !== SEPARATOR);
  const term = termWidth();
  const cell = (col, r) => {
    const v = r[col.i] ?? '';
    return col.compacted ? col.compact.cell(v) : v;
  };
  const head = (col) => (col.compacted ? col.compact.header ?? col.header : col.header);
  const natural = (col) => {
    const n = Math.max(width(head(col)), ...rows.map((r) => width(cell(col, r))));
    return col.max ? Math.min(n, col.max) : n;
  };
  let w = columns.map(natural);
  const total = () => w.reduce((a, b) => a + b, 0) + 3 * columns.length + 1;

  const shrinkFlex = (floor) => {
    for (let i = columns.length - 1; i >= 0 && total() > term; i--) {
      if (!columns[i].flex) continue;
      w[i] = Math.max(floor(columns[i]), w[i] - (total() - term));
    }
  };

  const hidden = [];
  if (term) {
    shrinkFlex((col) => col.min ?? 8);
    // Still too wide: compact, then hide, the least important columns first.
    const steps = [];
    for (const col of columns) {
      if (col.compact) steps.push({ col, p: col.compact.at, kind: 'compact' });
      if (col.drop) steps.push({ col, p: col.drop, kind: 'hide' });
    }
    steps.sort((a, b) => b.p - a.p);
    for (const step of steps) {
      if (total() <= term) break;
      if (step.kind === 'compact') step.col.compacted = true;
      else {
        hidden.push(step.col.header);
        columns = columns.filter((col) => col !== step.col);
      }
      w = columns.map(natural);
      shrinkFlex((col) => col.min ?? 8);
    }
    // Last resort: squeeze flex columns further.
    shrinkFlex(() => 3);
  }

  // Make room for the footer if needed (never wider than the terminal).
  const inner = () => total() - 2;
  const need = Math.max(0, ...allFooter.map(([l, r]) => width(l) + width(r) + 4));
  if (need > inner()) {
    const room = term ? Math.max(0, term - total()) : Infinity;
    const i = Math.max(0, columns.findIndex((col) => col.flex));
    w[i] += Math.min(need - inner(), room);
  }

  const b = c.gray;
  const line = (l, fill, mid, r) => b(l + w.map((x) => fill.repeat(x + 2)).join(mid) + r);
  const row = (cells, style = (s) => s) =>
    b('║') +
    cells
      .map((text, i) => {
        const fit = width(text) > w[i] ? truncate(text, w[i]) : text;
        return ' ' + pad(style(fit), w[i], columns[i].align) + ' ';
      })
      .join(b('│')) +
    b('║');

  const out = [line('╔', '═', '╤', '╗'), row(columns.map(head), c.bold), line('╟', '─', '┼', '╢')];
  for (const r of allRows) out.push(r === SEPARATOR ? line('╟', '─', '┼', '╢') : row(columns.map((col) => cell(col, r))));

  const footer = [...allFooter];
  if (hidden.length) footer.push([c.dim(`Hidden to fit: ${hidden.join(', ')}`), '']);
  if (footer.length) {
    out.push(line('╟', '─', '┴', '╢'));
    const textW = inner() - 2;
    const boxed = (s) => b('║') + ' ' + pad(s, textW) + ' ' + b('║');
    for (const [l, r] of footer) {
      if (width(l) + width(r) + 1 <= textW) {
        out.push(boxed(l + ' '.repeat(Math.max(1, textW - width(l) - width(r))) + r));
        continue;
      }
      for (const part of wrapText(l, textW)) out.push(boxed(part));
      if (width(r)) out.push(boxed(pad(clip(r, textW), textW, 'right')));
    }
    out.push(b('╚' + '═'.repeat(inner()) + '╝'));
  } else {
    out.push(line('╚', '═', '╧', '╝'));
  }
  return out.join('\n');
}

/**
 * Lay out a row of text pieces on as many lines as the terminal needs: pieces
 * that don't fit move to an indented line below instead of wrapping mid-word.
 */
export function flow(pieces, { indent = 6, gap = 2, max = termWidth() } = {}) {
  const parts = pieces.filter((p) => p && width(String(p).trim()));
  const joined = parts.join(' '.repeat(gap));
  if (!max || width(joined) <= max) return joined;
  const lead = ' '.repeat(indent);
  const lines = [];
  let line = '';
  for (const p of parts) {
    if (line && width((line + ' '.repeat(gap) + p).trimEnd()) <= max) {
      line += ' '.repeat(gap) + p;
      continue;
    }
    if (line) lines.push(line);
    const first = !line && !lines.length;
    const text = first ? p : lead + p.trim();
    if (width(text.trimEnd()) <= max) line = text;
    else {
      // Too long even on its own line: word-wrap it, keeping the indent.
      const body = first ? p : p.trim();
      const wrapped = wrapText(body, max - (first ? 0 : indent));
      lines.push(...wrapped.slice(0, -1).map((l, i) => (first && i === 0 ? l : lead + l)));
      line = (first && wrapped.length === 1 ? '' : lead) + wrapped.at(-1);
    }
  }
  lines.push(line);
  return lines.map((l) => clip(l.trimEnd(), max)).join('\n');
}
