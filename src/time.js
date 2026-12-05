// Duration / date parsing and formatting. All times are epoch milliseconds.

export class InputError extends Error {}

const UNIT = { d: 86_400_000, h: 3_600_000, m: 60_000, s: 1_000 };
const DAY = UNIT.d;

/**
 * Parse a human duration into milliseconds.
 *   "1h2m3s", "1h 30m", "90m", "1.5h", "45" (bare number = minutes), "1:30" (h:mm), "1:30:15"
 */
export function parseDuration(input) {
  const s = String(input ?? '').trim().toLowerCase().replace(/\s+/g, '');
  if (!s) throw new InputError('Empty duration');

  if (/^\d+(\.\d+)?$/.test(s)) return Math.round(parseFloat(s) * UNIT.m);

  const clock = s.match(/^(\d+):(\d{2})(?::(\d{2}))?$/);
  if (clock) {
    const [, h, m, sec = '0'] = clock;
    return (+h * 3600 + +m * 60 + +sec) * 1000;
  }

  let total = 0;
  let consumed = 0;
  for (const m of s.matchAll(/(\d+(?:\.\d+)?)([dhms])/g)) {
    total += parseFloat(m[1]) * UNIT[m[2]];
    consumed += m[0].length;
  }
  if (consumed !== s.length || consumed === 0) {
    throw new InputError(`Invalid duration "${input}". Examples: 1h30m, 45m, 1.5h, 2h5m10s`);
  }
  return Math.round(total);
}

const pad2 = (n) => String(n).padStart(2, '0');

/** "00h 36m 08s" (the classic format), or compact "36m 08s" / "1h 02m" */
export function formatDuration(ms, { compact = false } = {}) {
  const neg = ms < 0;
  let sec = Math.floor(Math.abs(ms) / 1000);
  const h = Math.floor(sec / 3600);
  sec -= h * 3600;
  const m = Math.floor(sec / 60);
  sec -= m * 60;
  const sign = neg ? '-' : '';
  if (!compact) return `${sign}${pad2(h)}h ${pad2(m)}m ${pad2(sec)}s`;
  if (h) return `${sign}${h}h ${pad2(m)}m`;
  if (m) return `${sign}${m}m ${pad2(sec)}s`;
  return `${sign}${sec}s`;
}

/** "01:02:03" stopwatch style */
export function formatClock(ms) {
  const sec = Math.floor(Math.max(0, ms) / 1000);
  return `${pad2(Math.floor(sec / 3600))}:${pad2(Math.floor((sec % 3600) / 60))}:${pad2(sec % 60)}`;
}

export function formatTime(t) {
  const d = new Date(t);
  return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

export function formatDate(t, fmt = 'dd/mm', { year = false } = {}) {
  const d = new Date(t);
  const dd = pad2(d.getDate());
  const mm = pad2(d.getMonth() + 1);
  const yyyy = d.getFullYear();
  if (fmt === 'iso') return year ? `${yyyy}-${mm}-${dd}` : `${mm}-${dd}`;
  const base = fmt === 'mm/dd' ? `${mm}/${dd}` : `${dd}/${mm}`;
  return year ? `${base}/${yyyy}` : base;
}

export function formatDateRange(from, to, fmt) {
  const year = new Date(from).getFullYear() !== new Date().getFullYear();
  const a = formatDate(from, fmt, { year });
  const b = formatDate(to, fmt, { year });
  return a === b ? a : `${a} → ${b}`;
}

/** "5m ago", "2h ago", "3d ago" */
export function formatAgo(ms) {
  if (ms < 60_000) return 'just now';
  if (ms < UNIT.h) return `${Math.floor(ms / UNIT.m)}m ago`;
  if (ms < DAY) return `${Math.floor(ms / UNIT.h)}h ago`;
  return `${Math.floor(ms / DAY)}d ago`;
}

export function startOfDay(t) {
  const d = new Date(t);
  d.setHours(0, 0, 0, 0);
  return d.getTime();
}

/**
 * Midnight n calendar days after (or before) the day of t. Days are not always
 * 24h long: on a daylight-saving change one is 23h or 25h.
 */
export function addDays(t, n) {
  const d = new Date(t);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n).getTime();
}

function parseCalendarDate(s, fmt) {
  // 2026-11-21
  let m = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})$/);
  if (m) return new Date(+m[1], +m[2] - 1, +m[3]).getTime();
  // 21/11 or 21/11/2026 (or mm/dd depending on config)
  m = s.match(/^(\d{1,2})\/(\d{1,2})(?:\/(\d{4}))?$/);
  if (m) {
    const [a, b] = [+m[1], +m[2]];
    const [day, month] = fmt === 'mm/dd' ? [b, a] : [a, b];
    return new Date(m[3] ? +m[3] : new Date().getFullYear(), month - 1, day).getTime();
  }
  return null;
}

/**
 * Start of a day-ish range boundary, for --since / --until.
 *   today, yesterday, week, month, 7d, 2026-11-01, 21/11
 */
export function parseDay(input, now, fmt) {
  const s = String(input).trim().toLowerCase();
  const today = startOfDay(now);
  if (s === 'today') return today;
  if (s === 'yesterday') return addDays(today, -1);
  if (s === 'week') {
    const dow = (new Date(today).getDay() + 6) % 7; // monday = 0
    return addDays(today, -dow);
  }
  if (s === 'month') {
    const d = new Date(today);
    return new Date(d.getFullYear(), d.getMonth(), 1).getTime();
  }
  const rel = s.match(/^(\d+)d$/);
  if (rel) return addDays(today, -rel[1]);
  const cal = parseCalendarDate(s, fmt);
  if (cal != null && !Number.isNaN(cal)) return cal;
  throw new InputError(`Invalid date "${input}". Use today, yesterday, week, month, 7d, 2026-11-01 or 21/11`);
}

/**
 * One end of a --since / --until range. Day-ish inputs (today, month, 7d,
 * 21/11…) cover the whole day; times are exact:
 *   "10:30" (today), "2026-11-21 10:30", "2h" / "30m" (= that long ago)
 * Returns { t, exact }. For --until, a day-ish input means the end of that day.
 */
export function parseBound(input, now, fmt) {
  const s = String(input).trim().toLowerCase();
  const hm = s.match(/^(\d{1,2}):(\d{2})$/);
  if (hm) {
    const d = new Date(now);
    d.setHours(+hm[1], +hm[2], 0, 0);
    return { t: d.getTime(), exact: true };
  }
  const dt = s.match(/^(\d{4})-(\d{1,2})-(\d{1,2})[ t](\d{1,2}):(\d{2})$/);
  if (dt) return { t: new Date(+dt[1], +dt[2] - 1, +dt[3], +dt[4], +dt[5]).getTime(), exact: true };
  // "2h", "30m", "1h30m" ago (but "7d" stays day-ish: from the start of that day)
  if (/[hms]/.test(s) && /^[\d.hms]+$/.test(s)) return { t: now - parseDuration(s), exact: true };
  return { t: parseDay(s, now, fmt), exact: false };
}

/**
 * A point in time for --at:
 *   "10:30" (today), "15m" (15 minutes ago), "2026-11-21 10:30"
 */
/**
 * A moment in the past, for --at and session edits:
 *   10:30                 the most recent 10:30 (yesterday's if today's is still ahead),
 *                         or 10:30 on `base`'s day when a base is given
 *   yesterday 18:00, today 9:00, 04/12 18:00, "2026-11-21 10:30"
 *   15m, 1h30m            that long ago
 */
export function parseAt(input, now, { base = null, fmt = 'dd/mm' } = {}) {
  const s = String(input).trim().toLowerCase().replace(/\s+/g, ' ');
  const bad = () => new InputError(`Invalid time "${input}". Use 10:30, "yesterday 18:00", "04/12 18:00", 15m (= 15 minutes ago) or "2026-11-21 10:30"`);
  const at = (day, h, m) => {
    if (+h > 23 || +m > 59) throw bad();
    const d = new Date(day);
    d.setHours(+h, +m, 0, 0);
    return d.getTime();
  };
  let t;
  let m;
  if ((m = s.match(/^(\d{1,2}):(\d{2})$/))) {
    t = at(base ?? now, m[1], m[2]);
    if (base == null && t > now + 1000) t = at(addDays(now, -1), m[1], m[2]);
  } else if ((m = s.match(/^(today|yesterday) (\d{1,2}):(\d{2})$/))) {
    t = at(m[1] === 'today' ? now : addDays(now, -1), m[2], m[3]);
  } else if ((m = s.match(/^(\d{1,2}\/\d{1,2}(?:\/\d{4})?) (\d{1,2}):(\d{2})$/))) {
    const day = parseCalendarDate(m[1], fmt);
    if (day == null || Number.isNaN(day)) throw bad();
    t = at(day, m[2], m[3]);
  } else if (/^\d{4}-\d{2}-\d{2}[ t]\d{1,2}:\d{2}/.test(s)) {
    t = new Date(s.replace(/[ t]/, 'T').toUpperCase()).getTime();
  } else {
    try {
      t = now - parseDuration(s);
    } catch {
      throw bad();
    }
  }
  if (Number.isNaN(t)) throw bad();
  if (t > now + 1000) throw new InputError(`"${input}" is in the future`);
  return t;
}

export function roundUp(ms, unit) {
  if (!unit) return ms;
  return Math.ceil(ms / unit) * unit;
}

const WEEKDAYS = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'];

/**
 * A deadline (a moment ahead, usually). A day without a time means the end of that day (23:59).
 *   "18:00"                     today at 18:00 (tomorrow if that already passed)
 *   "tomorrow", "fri 18:00"     next such day, end of day or at the time given
 *   "05/12", "05/12 18:00", "2026-12-05 18:00"   a date (this year, or next if already gone)
 *   "3h", "in 2d", "+90m"       that long from now
 */
export function parseDue(input, now, fmt = 'dd/mm') {
  const raw = String(input ?? '').trim();
  const s = raw.toLowerCase().replace(/\s+/g, ' ');
  const bad = () =>
    new InputError(`Invalid deadline "${raw}". Use 18:00, tomorrow, "fri 18:00", "05/12 18:00", "2026-12-05 18:00" or 3h / 2d (from now)`);
  if (!s) throw bad();

  const rel = s.match(/^(?:in |\+)?\s*((?:\d+(?:\.\d+)?[dhms] ?)+)$/);
  if (rel) return now + parseDuration(rel[1]);

  const m = s.match(/^(.*?)(?:[ t]?(\d{1,2}):(\d{2}))?$/);
  const [, dayPart, hh, mm] = m;
  const day = dayPart.trim();
  if (hh != null && (+hh > 23 || +mm > 59)) throw bad();
  const at = (d) => {
    const x = new Date(d);
    if (hh != null) x.setHours(+hh, +mm, 0, 0);
    else x.setHours(23, 59, 0, 0);
    return x.getTime();
  };

  if (!day) {
    if (hh == null) throw bad();
    const t = at(now);
    return t <= now ? at(addDays(now, 1)) : t;
  }
  if (day === 'today') return at(now);
  if (day === 'tomorrow') return at(addDays(now, 1));
  const wd = day.length >= 3 ? WEEKDAYS.findIndex((w) => w.startsWith(day)) : -1;
  if (wd >= 0) {
    const ahead = (wd - new Date(now).getDay() + 7) % 7;
    let t = at(addDays(now, ahead));
    if (t <= now) t = at(addDays(now, 7));
    return t;
  }
  const cal = parseCalendarDate(day, fmt);
  if (cal == null || Number.isNaN(cal)) throw bad();
  let t = at(cal);
  // "05/01" typed in December means next January.
  if (!/\d{4}/.test(day) && t < startOfDay(now)) {
    const d = new Date(cal);
    d.setFullYear(d.getFullYear() + 1);
    t = at(d.getTime());
  }
  return t;
}

/** "in 3h 20m" / "2d 04h" style compact span, for countdowns. */
export function formatSpan(ms) {
  const min = Math.floor(Math.abs(ms) / 60_000);
  const d = Math.floor(min / 1440);
  const h = Math.floor((min % 1440) / 60);
  const m = min % 60;
  if (!min && ms) return '<1m';
  if (d) return `${d}d ${pad2(h)}h`;
  if (h) return `${h}h ${pad2(m)}m`;
  return `${m}m`;
}

/** "09:00-18:00" → { start, end } in minutes after midnight. */
export function parseWorkHours(spec) {
  const m = String(spec ?? '').trim().match(/^(\d{1,2}):(\d{2})\s*-\s*(\d{1,2}):(\d{2})$/);
  const start = m && +m[1] * 60 + +m[2];
  const end = m && +m[3] * 60 + +m[4];
  if (!m || +m[2] > 59 || +m[4] > 59 || end > 24 * 60 || start >= end) {
    throw new InputError(`Invalid work hours "${spec}". Use a range within one day, like 09:00-18:00`);
  }
  return { start, end };
}

/** Working time between two moments: all of it, or only the work hours of each day. */
export function workTime(from, to, spec) {
  if (to <= from) return 0;
  if (!spec) return to - from;
  const { start, end } = parseWorkHours(spec);
  let total = 0;
  for (let day = startOfDay(from); day < to; day = addDays(day, 1)) {
    const d = new Date(day);
    const a = new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, start).getTime();
    const b = new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, end).getTime();
    total += Math.max(0, Math.min(b, to) - Math.max(a, from));
  }
  return total;
}
