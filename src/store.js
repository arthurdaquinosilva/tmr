import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

export const SCHEMA_VERSION = 1;

export const DEFAULT_CONFIG = {
  exclusive: false, // starting a task pauses every other running task
  dateFormat: 'dd/mm', // dd/mm | mm/dd | iso
  rate: 0, // default hourly rate for reports (0 = off)
  currency: '$',
  round: '', // round each task's total up in reports, e.g. 15m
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
    key: typeof raw.key === 'string' && raw.key.trim() ? raw.key : mapKey,
    description: typeof raw.description === 'string' ? raw.description : '',
    createdAt: validDate(raw.createdAt) ? raw.createdAt : (sessions[0]?.start ?? adjustments[0]?.at ?? new Date().toISOString()),
    // A finished task can't have a running session.
    finishedAt: validDate(raw.finishedAt) && !(sessions.length && !sessions.at(-1).end) ? raw.finishedAt : null,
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
  return { version: SCHEMA_VERSION, tasks, config };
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

/** Atomic write; the previous version is kept as db.json.bak (used by `tmr undo`). */
export function save(db) {
  const file = dbPath();
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const config = Object.fromEntries(Object.entries(db.config).filter(([k, v]) => DEFAULT_CONFIG[k] !== v));
  if (fs.existsSync(file)) fs.copyFileSync(file, backupPath());
  writeAtomic(file, JSON.stringify({ version: SCHEMA_VERSION, tasks: db.tasks, config }, null, 2) + '\n');
}

/** Swap db.json and db.json.bak. Running it twice is a redo. Returns the backup's mtime. */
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

function lockIsStale(lock) {
  let pid;
  try {
    pid = Number(fs.readFileSync(lock, 'utf8'));
  } catch {
    return false; // vanished or unreadable: just retry
  }
  if (!pid) return Date.now() - fs.statSync(lock).mtimeMs > 30_000;
  try {
    process.kill(pid, 0);
    return false;
  } catch (err) {
    return err.code === 'ESRCH';
  }
}

/** Run fn while holding an exclusive lock on the data file (like git's index.lock). */
export async function withLock(fn, { timeout = 5000 } = {}) {
  const lock = lockPath();
  fs.mkdirSync(path.dirname(lock), { recursive: true });
  const deadline = Date.now() + timeout;
  for (;;) {
    try {
      fs.writeFileSync(lock, String(process.pid), { flag: 'wx', mode: 0o600 });
      break;
    } catch (err) {
      if (err.code !== 'EEXIST') throw err;
      if (lockIsStale(lock)) {
        fs.rmSync(lock, { force: true });
        continue;
      }
      if (Date.now() > deadline) {
        throw new StoreError(`Another tmr process is using ${dbPath()}.\n  If none is running, delete ${lock}`);
      }
      sleep(25);
    }
  }
  const release = () => fs.rmSync(lock, { force: true });
  process.once('exit', release);
  try {
    return await fn();
  } finally {
    release();
    process.removeListener('exit', release);
  }
}
