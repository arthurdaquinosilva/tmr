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
  if (!process.stdout.isTTY) return 0;
  // Ask the terminal now: Node's cached .columns only updates on SIGWINCH, which
  // some terminals and multiplexers never send, so a live view would keep its old width.
  const size = [0, 0];
  // @ts-ignore: the tty handle is internal, but it is how Node itself reads the size
  const handle = process.stdout._handle;
  if (handle?.getWindowSize && handle.getWindowSize(size) === 0 && size[0] > 0) return size[0];
  return process.stdout.columns || 0;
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
  // Keep "✔ fits", "· due" and "1d 11h" together: a symbol stays with the next word, a span with its unit.
  const words = [];
  for (const word of String(s).split(' ')) {
    const prev = words.length ? strip(words.at(-1)).split(' ').at(-1) : '';
    const glue = /^[^\p{L}\p{N}\s]$/u.test(prev) || (/^\d+[dh]$/.test(prev) && /^\d\d[hm]\b/.test(strip(word)));
    if (glue && width(words.at(-1) + ' ' + word) <= max) words[words.length - 1] += ' ' + word;
    else words.push(word);
  }
  const lines = [];
  let line = '';
  let seen = '';
  for (const word of words) {
    if (width(word) > max) {
      // A single word longer than a line: split it across lines, losing nothing.
      if (width(line)) lines.push(line + (enabled ? '\x1b[0m' : ''));
      let chunk = seen;
      let cw = 0;
      for (const t of tokens(word)) {
        if (t.esc) {
          chunk += t.esc;
          seen += t.esc;
          continue;
        }
        if (cw + t.w > max) {
          lines.push(chunk + (enabled ? '\x1b[0m' : ''));
          chunk = seen;
          cw = 0;
        }
        chunk += t.ch;
        cw += t.w;
      }
      line = chunk;
      continue;
    }
    const candidate = width(line) ? `${line} ${word}` : line + word;
    if (width(candidate) > max && width(line)) {
      lines.push(line + (enabled ? '\x1b[0m' : ''));
      line = seen + word;
    } else line = candidate;
    for (const t of tokens(word)) if (t.esc) seen += t.esc;
  }
  if (width(line) || !lines.length) lines.push(line);
  return lines;
}

/**
 * @typedef {object} Column
 * @property {string} header
 * @property {'left' | 'right' | 'center'} [align]
 * @property {number} [max]      widest the column gets; longer cells wrap inside it
 * @property {{ at?: number, header?: string, cell: (v: string) => string }} [compact]
 *   a narrower form (e.g. Status as just its icon), used before giving up on the table
 * @property {boolean} [flex]    (kept for callers; no longer used)
 * @property {number} [min]      (kept for callers; no longer used)
 * @property {number} [drop]     (kept for callers; no longer used)
 */

/** Put this in a table's rows to draw a separator line there. */
export const SEPARATOR = Symbol('separator');

/**
 * A box table, or, when it doesn't fit the window, the same rows as records,
 * like MySQL's vertical output (\G): one block per row, one "Field: value" line
 * per column. Nothing is ever hidden or cut.
 *   columns: Column[]
 *   rows:    string[][]  (SEPARATOR draws a line in the table)
 *   footer:  [left, right][]  lines under the rows
 */
export function table({ columns: allColumns, rows: allRows, footer = [] }) {
  const columns = allColumns.map((col, i) => ({ ...col, i, compacted: false }));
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
  if (term && total() > term) {
    // A narrower form of a column (Status as its icon) may be enough to keep the table.
    for (const col of columns) if (col.compact) col.compacted = true;
    w = columns.map(natural);
  }
  if (term && total() > term) return records(columns.map((col) => ({ ...col, compacted: false })), rows, footer, term);

  // Make room for the footer if needed (never wider than the terminal).
  const inner = () => total() - 2;
  const need = Math.max(0, ...footer.map(([l, r]) => width(l) + width(r) + 4));
  if (need > inner()) {
    const room = term ? Math.max(0, term - total()) : Infinity;
    const i = Math.max(0, columns.findIndex((col) => col.flex));
    w[i] += Math.min(need - inner(), room);
  }

  const b = c.gray;
  const line = (l, fill, mid, r) => b(l + w.map((x) => fill.repeat(x + 2)).join(mid) + r);
  // A row is as tall as its tallest cell: text longer than a column's max wraps inside it.
  const row = (cells, style = (s) => s, { wrap = true } = {}) => {
    const parts = cells.map((text, i) => {
      if (width(text) <= w[i]) return [text];
      return wrap ? wrapText(text, w[i]).map((l) => clip(l, w[i])) : [truncate(text, w[i])];
    });
    const height = Math.max(...parts.map((p) => p.length));
    const lines = [];
    for (let k = 0; k < height; k++) {
      lines.push(b('║') + parts.map((p, i) => ' ' + pad(style(p[k] ?? ''), w[i], columns[i].align) + ' ').join(b('│')) + b('║'));
    }
    return lines;
  };

  const out = [line('╔', '═', '╤', '╗'), ...row(columns.map(head), c.bold, { wrap: false }), line('╟', '─', '┼', '╢')];
  for (const r of allRows) {
    if (r === SEPARATOR) out.push(line('╟', '─', '┼', '╢'));
    else out.push(...row(columns.map((col) => cell(col, r))));
  }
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
 * Records, for when the table is too wide: one block per row with a "Field │ value"
 * line per column (like MySQL's vertical output), in the same box as the table.
 *   ╔═════════════╤═══════════════════════╗
 *   ║          ID │ t27                   ║
 *   ║      Status │ ● running             ║
 *   ║ Description │ T-30938 #35 roguelike ║
 *   ╟─────────────┼───────────────────────╢
 *   ║          ID │ t28                   ║
 */
function records(columns, rows, footer, term) {
  const b = c.gray;
  const labels = columns.map((col) => col.header || ' ');
  const labelW = Math.max(...labels.map(width));
  const longest = Math.max(...rows.flatMap((r) => columns.map((col) => width(r[col.i] ?? ''))));
  const footerW = Math.max(0, ...footer.map(([l, r]) => width(l) + width(r) + 2)) - labelW - 3;
  const valueW = Math.max(8, Math.min(term - labelW - 7, Math.max(longest, footerW)));
  const inner = labelW + valueW + 5;
  const line = (l, mid, r, fill = '─') => b(l + fill.repeat(labelW + 2) + mid + fill.repeat(valueW + 2) + r);

  const out = [line('╔', '╤', '╗', '═')];
  rows.forEach((r, n) => {
    if (n) out.push(line('╟', '┼', '╢'));
    columns.forEach((col, i) => {
      const value = r[col.i] ?? '';
      const parts = width(value) <= valueW ? [value] : wrapText(value, valueW).map((l) => clip(l, valueW));
      parts.forEach((part, k) => {
        const label = k ? '' : c.dim(labels[i]);
        out.push(b('║') + ' ' + pad(label, labelW, 'right') + ' ' + b('│') + ' ' + pad(part, valueW) + ' ' + b('║'));
      });
    });
  });
  if (footer.length) {
    out.push(line('╟', '┴', '╢'));
    const textW = inner - 2;
    const boxed = (x) => b('║') + ' ' + pad(x, textW) + ' ' + b('║');
    for (const [l, r] of footer) {
      if (width(l) + width(r) + 1 <= textW) {
        out.push(boxed(l + ' '.repeat(Math.max(1, textW - width(l) - width(r))) + r));
        continue;
      }
      for (const part of wrapText(l, textW)) out.push(boxed(clip(part, textW)));
      if (width(r)) out.push(boxed(pad(clip(r, textW), textW, 'right')));
    }
    out.push(b('╚' + '═'.repeat(inner) + '╝'));
  } else {
    out.push(line('╚', '╧', '╝', '═'));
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
