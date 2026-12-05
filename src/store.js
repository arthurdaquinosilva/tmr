import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

// v2: tasks have a numeric id (shown as t1, t2…) and the file keeps nextId.
// v3: tasks have tags. Older versions refuse v3 files instead of dropping the tags.
export const SCHEMA_VERSION = 3;

export const DEFAULT_CONFIG = {
  exclusive: false, // starting a task pauses every other running task
  dateFormat: 'dd/mm', // dd/mm | mm/dd | iso
  rate: 0, // default hourly rate for reports (0 = off)
  currency: '$',
  round: '', // round each task's total up in reports, e.g. 15m
  threshold: '', // durations at or above this are highlighted, e.g. 8h
  workHours: '', // deadline forecasts only count these hours of each day, e.g. 09:00-18:00
  parallel: 'auto', // tasks worked at once in deadline forecasts: a number, or auto = the timers running now
  warnAfter: '12h', // flag a timer running longer than this in one go: probably forgotten ('' = off)
  color: 'auto', // auto | always | never
};

export class StoreError extends Error {}

export function dataDir() {
  if (process.env.TMR_HOME) return process.env.TMR_HOME;
  const base = process.env.XDG_CONFIG_HOME || path.join(os.homedir(), '.config');
  return path.join(base, 'tmr');
}

export const dbPath = () => path.join(dataDir(), 'db.json');
export const backupPath = () => `${dbPath()}.bak`;
const lockPath = () => `${dbPath()}.lock`;

// ───────────────────────── validation ─────────────────────────

const validDate = (v) => typeof v === 'string' && !Number.isNaN(Date.parse(v));
const validId = (v) => Number.isInteger(v) && v > 0;

/**
 * Give every task without a (unique) id the next free one, oldest task first.
 * Ids are never reused: nextId only grows, so t3 keeps meaning the same task.
 */
export function assignIds(db) {
  const seen = new Set();
  const missing = [];
  for (const t of Object.values(db.tasks)) {
    if (validId(t.id) && !seen.has(t.id)) seen.add(t.id);
    else missing.push(t);
  }
  let next = Math.max(validId(db.nextId) ? db.nextId : 1, ...[...seen].map((id) => id + 1));
  missing.sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt) || a.key.localeCompare(b.key));
  for (const t of missing) t.id = next++;
  db.nextId = next;
}

function normalizeTask(mapKey, raw, file) {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    throw new StoreError(`${file} is corrupted: task "${mapKey}" is not an object`);
  }
  const sessions = (Array.isArray(raw.sessions) ? raw.sessions : [])
    .filter((s) => s && validDate(s.start))
    .map((s) => (validDate(s.end) ? { start: s.start, end: s.end } : { start: s.start }));
  // Only the last session may be open.
  sessions.forEach((s, i) => {
    if (!s.end && i < sessions.length - 1) s.end = sessions[i + 1].start;
  });
  const adjustments = (Array.isArray(raw.adjustments) ? raw.adjustments : [])
    .filter((a) => a && Number.isFinite(a.ms) && validDate(a.at))
    .map((a) => ({ ms: a.ms, at: a.at, note: typeof a.note === 'string' ? a.note : '' }));
  return {
    id: validId(raw.id) ? raw.id : null,
    key: typeof raw.key === 'string' && raw.key.trim() ? raw.key : mapKey,
    description: typeof raw.description === 'string' ? raw.description : '',
    tags: Array.isArray(raw.tags) ? [...new Map(raw.tags.filter((g) => typeof g === 'string' && g).map((g) => [g.toLowerCase(), g])).values()] : [],
    createdAt: validDate(raw.createdAt) ? raw.createdAt : (sessions[0]?.start ?? adjustments[0]?.at ?? new Date().toISOString()),
    // A finished task can't have a running session.
    finishedAt: validDate(raw.finishedAt) && !(sessions.length && !sessions.at(-1).end) ? raw.finishedAt : null,
    due: validDate(raw.due) ? raw.due : null,
    estimate: Number.isFinite(raw.estimate) && raw.estimate > 0 ? raw.estimate : null,
    sessions,
    adjustments,
  };
}

function normalize(data, file) {
  if (!data || typeof data !== 'object' || Array.isArray(data)) throw new StoreError(`${file} is corrupted: expected a JSON object`);
  if (Number(data.version) > SCHEMA_VERSION) {
    throw new StoreError(`${file} was written by a newer version of tmr (schema v${data.version}). Please upgrade tmr.`);
  }
  const tasks = {};
  for (const [k, raw] of Object.entries(data.tasks ?? {})) {
    const task = normalizeTask(k, raw, file);
    tasks[task.key] = task;
  }
  const config = { ...DEFAULT_CONFIG };
  for (const [k, v] of Object.entries(data.config ?? {})) {
    if (k in DEFAULT_CONFIG && typeof v === typeof DEFAULT_CONFIG[k]) config[k] = v;
  }
  const db = { version: SCHEMA_VERSION, nextId: data.nextId, tasks, config };
  assignIds(db);
  return db;
}

// ───────────────────────── read / write ─────────────────────────

export function load() {
  const file = dbPath();
  let text;
  try {
    text = fs.readFileSync(file, 'utf8');
  } catch (err) {
    if (err.code === 'ENOENT') return normalize({}, file);
    throw new StoreError(`Could not read ${file}: ${err.message}`);
  }
  let data;
  try {
    data = JSON.parse(text);
  } catch (err) {
    throw new StoreError(`${file} is not valid JSON (${err.message}).\n  The previous version is in ${backupPath()} — run \`tmr undo\` to restore it.`);
  }
  return normalize(data, file);
}

function writeAtomic(file, text) {
  const tmp = `${file}.${process.pid}.tmp`;
  fs.writeFileSync(tmp, text, { mode: 0o600 });
  fs.renameSync(tmp, file);
}

// ───────────────────────── history (undo / redo) ─────────────────────────

/** How many changes `tmr undo` can go back. */
export const HISTORY_SIZE = 100;

const historyDir = () => path.join(dataDir(), 'history');
const historyIndex = () => path.join(historyDir(), 'index.json');

/**
 * The undo and redo stacks, oldest first. Each entry is a snapshot of db.json
 * as it was before (undo) or after (redo) the change made by `command`:
 *   { file, at, command }   file is relative to the history folder.
 */
export function readHistory() {
  try {
    const data = JSON.parse(fs.readFileSync(historyIndex(), 'utf8'));
    const valid = (e) => e && typeof e.file === 'string' && /^[\w.-]+$/.test(e.file) && Number.isFinite(e.at);
    return { undo: (data.undo ?? []).filter(valid), redo: (data.redo ?? []).filter(valid) };
  } catch {
    return { undo: [], redo: [] };
  }
}

function writeHistory(h) {
  writeAtomic(historyIndex(), JSON.stringify(h, null, 2) + '\n');
}

let snapSeq = 0;
/** Copy db.json into the history folder and return the snapshot's file name. */
function snapshot(at) {
  fs.mkdirSync(historyDir(), { recursive: true, mode: 0o700 });
  const file = `${at}-${process.pid}-${snapSeq++}.json`;
  fs.copyFileSync(dbPath(), path.join(historyDir(), file));
  fs.chmodSync(path.join(historyDir(), file), 0o600);
  return file;
}

const dropSnapshots = (entries) => {
  for (const e of entries) fs.rmSync(path.join(historyDir(), e.file), { force: true });
};

/** Put a snapshot back as db.json (atomically). */
function restore(entry) {
  const text = fs.readFileSync(path.join(historyDir(), entry.file), 'utf8');
  writeAtomic(dbPath(), text);
  fs.rmSync(path.join(historyDir(), entry.file), { force: true });
}

/**
 * Atomic write. The version it replaces goes on the undo stack (labelled with
 * the command that changed it) and also stays in db.json.bak.
 */
export function save(db, { command = '' } = {}) {
  const file = dbPath();
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const config = Object.fromEntries(Object.entries(db.config).filter(([k, v]) => DEFAULT_CONFIG[k] !== v));
  assignIds(db);
  if (fs.existsSync(file)) {
    const at = Date.now();
    const h = readHistory();
    h.undo.push({ file: snapshot(at), at, command });
    dropSnapshots(h.redo); // a new change makes the undone ones unreachable, like in an editor
    h.redo = [];
    dropSnapshots(h.undo.splice(0, Math.max(0, h.undo.length - HISTORY_SIZE)));
    writeHistory(h);
    fs.copyFileSync(file, backupPath());
  }
  writeAtomic(file, JSON.stringify({ version: SCHEMA_VERSION, nextId: db.nextId, tasks: db.tasks, config }, null, 2) + '\n');
}

/**
 * Step back (undo) or forward (redo) `steps` changes. Returns the entries that
 * were applied, most recent first: [{ at, command }].
 */
export function travel(direction, steps = 1) {
  const h = readHistory();
  const [from, to] = direction === 'undo' ? [h.undo, h.redo] : [h.redo, h.undo];
  if (!from.length) {
    // Data from before tmr kept a history: fall back to the single backup once.
    if (direction === 'undo' && !h.redo.length && fs.existsSync(backupPath()) && !fs.existsSync(historyIndex())) {
      const at = swapWithBackup();
      return [{ at, command: '' }];
    }
    throw new StoreError(direction === 'undo' ? 'Nothing to undo' : 'Nothing to redo');
  }
  const done = [];
  for (let i = 0; i < steps && from.length; i++) {
    const entry = from.pop();
    const now = Date.now();
    to.push({ file: snapshot(now), at: entry.at, command: entry.command });
    restore(entry);
    done.push(entry);
  }
  writeHistory(h);
  return done;
}

/** Swap db.json and db.json.bak (how undo worked before the history). Returns the backup's mtime. */
export function swapWithBackup() {
  const file = dbPath();
  const bak = backupPath();
  if (!fs.existsSync(bak)) throw new StoreError('Nothing to undo yet');
  const when = fs.statSync(bak).mtimeMs;
  const tmp = `${file}.${process.pid}.swap`;
  if (fs.existsSync(file)) fs.renameSync(file, tmp);
  fs.renameSync(bak, file);
  if (fs.existsSync(tmp)) fs.renameSync(tmp, bak);
  return when;
}

// ───────────────────────── locking ─────────────────────────

const sleep = (ms) => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);

/** A lock younger than this is never stale: its owner may have just taken it. */
const LOCK_GRACE_MS = 1000;

/** The lock's file identity and owner, or null if it is gone. */
function readLock(lock) {
  try {
    const st = fs.statSync(lock);
    return { ino: st.ino, age: Date.now() - st.mtimeMs, pid: Number(fs.readFileSync(lock, 'utf8')) || 0 };
  } catch {
    return null; // released meanwhile: just retry
  }
}

/**
 * Is the lock left behind by a process that died? Only if it is old enough
 * (a fresh lock may belong to a process that has not written its pid yet) and its
 * owner is gone (or, with no pid in it, it is very old).
 */
function lockIsStale(info) {
  if (!info || info.age < LOCK_GRACE_MS) return false;
  if (!info.pid) return info.age > 30_000;
  try {
    process.kill(info.pid, 0);
    return false;
  } catch (err) {
    return err.code === 'ESRCH';
  }
}

/** Run fn while holding an exclusive lock on the data file (like git's index.lock). */
export async function withLock(fn, { timeout = 15_000 } = {}) {
  const lock = lockPath();
  fs.mkdirSync(path.dirname(lock), { recursive: true });
  const deadline = Date.now() + timeout;
  for (;;) {
    try {
      fs.writeFileSync(lock, String(process.pid), { flag: 'wx', mode: 0o600 });
      break;
    } catch (err) {
      // On Windows, a lock file another process is deleting can't be created yet (EPERM):
      // it is busy, like one that exists.
      const pendingDelete = process.platform === 'win32' && (err.code === 'EPERM' || err.code === 'EACCES');
      if (err.code !== 'EEXIST' && !pendingDelete) throw err;
      if (pendingDelete) {
        if (Date.now() > deadline) throw err;
        sleep(25);
        continue;
      }
      const info = readLock(lock);
      if (lockIsStale(info)) {
        // Remove only the lock we judged stale: if another process took the lock
        // in the meantime, the file is a new one (other inode, fresh) and stays.
        const now = readLock(lock);
        if (now && now.ino === info.ino && now.pid === info.pid && lockIsStale(now)) fs.rmSync(lock, { force: true });
        continue;
      }
      if (Date.now() > deadline) {
        throw new StoreError(`Another tmr process is using ${dbPath()}.\n  If none is running, delete ${lock}`);
      }
      sleep(25);
    }
  }
  // Release only our own lock, never one another process holds.
  const release = () => {
    if (readLock(lock)?.pid === process.pid) fs.rmSync(lock, { force: true });
  };
  process.once('exit', release);
  try {
    return await fn();
  } finally {
    release();
    process.removeListener('exit', release);
  }
}
