import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const BIN = fileURLToPath(new URL('../bin/tmr.js', import.meta.url));

function setup() {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'tmr-test-'));
  // COLUMNS is cleared so a value exported by the shell can't change the layout.
  const runWith = (env, ...args) => {
    const r = spawnSync(process.execPath, [BIN, ...args], { env: { ...process.env, TMR_HOME: home, NO_COLOR: '1', COLUMNS: '', ...env }, encoding: 'utf8' });
    return { code: r.status, out: r.stdout, err: r.stderr };
  };
  const run = (...args) => runWith({}, ...args);
  const runAsync = (...args) =>
    new Promise((resolve) => {
      const child = spawn(process.execPath, [BIN, ...args], { env: { ...process.env, TMR_HOME: home, NO_COLOR: '1', COLUMNS: '' } });
      let err = '';
      child.stderr.on('data', (d) => (err += d));
      child.on('close', (code) => resolve(code === 0 ? 0 : `${code}: ${err}`));
    });
  const db = () => JSON.parse(fs.readFileSync(path.join(home, 'db.json'), 'utf8'));
  return { home, run, runWith, runAsync, db };
}

test('start / pause / resume / finish show up in the report', () => {
  const { run } = setup();
  assert.equal(run('start', 'Database Task', 'tuning', '--at', '30m').code, 0);
  assert.equal(run('start', 'Git Task').code, 0);
  assert.equal(run('pause', 'Git Task').code, 0);
  run('start', 'Redis Task');
  run('finish', 'Redis Task');

  const { out } = run('report');
  assert.match(out, /● running\s+│ Database Task\s+│ tuning/);
  assert.match(out, /‖ paused\s+│ Git Task/);
  assert.match(out, /✔ finished\s+│ Redis Task/);
  assert.match(out, /3 tasks · ● 1 running · ‖ 1 paused · ✔ 1 finished/);
  assert.match(out, /Total 00h (29m 5\d|30m 0\d)s/);

  assert.match(run('report', '-s', 'paused').out, /1 task · ‖ 1 paused/);
  assert.match(run().out, /▶ 00:30:0\d/); // default command = status
});

test('pause without a task pauses everything; resume picks the last paused', () => {
  const { run, db } = setup();
  run('start', 'a');
  run('start', 'b');
  assert.match(run('pause').out, /Paused\s+a[\s\S]*Paused\s+b/);
  assert.match(run('resume').out, /Resumed\s+(a|b)/);
  const running = Object.values(db().tasks).filter((t) => t.sessions.at(-1) && !t.sessions.at(-1).end);
  assert.equal(running.length, 1);
});

test('switch and exclusive mode', () => {
  const { run } = setup();
  run('start', 'a');
  const out = run('switch', 'b').out;
  assert.match(out, /Paused\s+a/);
  assert.match(out, /Started\s+b/);
  run('config', 'exclusive', 'true');
  assert.match(run('start', 'c').out, /Paused\s+b/);
});

test('finish with no task needs exactly one running', () => {
  const { run } = setup();
  assert.match(run('finish').err, /Nothing is running/);
  run('start', 'a');
  run('start', 'b');
  const r = run('finish');
  assert.equal(r.code, 1);
  assert.match(r.err, /2 tasks are running/);
});

test('add / sub / rename / desc / log', () => {
  const { run } = setup();
  run('add', 'api', '1h30m', 'meeting');
  run('sub', 'api', '15m');
  assert.match(run('sub', 'api', '5h').err, /only has 1h 15m/);
  run('rename', 'api', 'API', 'v2');
  run('desc', 'API v2', 'new endpoints');
  const out = run('log', 'api v2').out;
  assert.match(out, /API v2\s+○ idle/);
  assert.match(out, /new endpoints/);
  assert.match(out, /\+01h 30m 00s │ meeting/);
  assert.match(out, /Total 01h 15m 00s/);
});

test('export formats', () => {
  const { run } = setup();
  run('add', 'a', '1h');
  const json = JSON.parse(run('export').out);
  assert.equal(json[0].seconds, 3600);
  assert.equal(json[0].status, 'idle');
  assert.match(run('export', '-f', 'csv').out, /^task,status/);
  assert.match(run('export', '-f', 'md').out, /\| idle \| a \|/);
});

test('delete requires a target and confirmation', () => {
  const { run, db } = setup();
  run('add', 'keep', '1m');
  run('add', 'tmp-1', '1m');
  run('add', 'tmp-2', '1m');
  assert.equal(run('rm').code, 1);
  assert.match(run('rm', 'tmp-*').err, /--yes/); // non-interactive
  assert.equal(run('rm', 'tmp-*', '-y').code, 0);
  assert.deepEqual(Object.keys(db().tasks), ['keep']);
});

test('import from time-tracker-cli', () => {
  const { home, run, db } = setup();
  const old = path.join(home, 'old.json');
  fs.writeFileSync(
    old,
    JSON.stringify({
      tasks: {
        'Done Task': { description: 'x', status: 'FINISHED', timings: [{ start: '2026-11-21T10:00:00Z', stop: '2026-11-21T10:30:00Z' }] },
        'Open Task': { description: '', status: 'IN_PROGRESS', timings: [{ start: '2026-11-21T11:00:00Z' }] },
      },
    }),
  );
  const r = run('import', old);
  assert.equal(r.code, 0);
  assert.match(r.out, /✔ finished\s+Done Task\s+00h 30m 00s/);
  assert.match(r.out, /● running\s+Open Task/);
  assert.equal(db().tasks['Done Task'].finishedAt, '2026-11-21T10:30:00.000Z');
  assert.match(run('import', old).err, /already exists/);
});

test('helpful errors', () => {
  const { run } = setup();
  assert.match(run('pasue').err, /Did you mean pause\?/);
  assert.match(run('start').err, /Missing arguments/);
  assert.match(run('report', 'a', 'b').err, /quote names with spaces/);
  assert.match(run('start', 'x', '--at', '99h99x').err, /Invalid time/);
  assert.match(run('report', '--bogus').err, /Unknown option '--bogus'/);
});

test('concurrent writers never lose data', async () => {
  const { runAsync, db } = setup();
  const codes = await Promise.all(Array.from({ length: 12 }, (_, i) => runAsync('add', `job-${i}`, '1m')));
  assert.deepEqual(codes, Array(12).fill(0));
  assert.equal(Object.keys(db().tasks).length, 12);
});

test('undo goes back many changes, redo goes forward, history lists them', () => {
  const { run, db, home } = setup();
  assert.match(run('undo').err, /Nothing to undo/);
  run('add', 'a', '1m');
  run('add', 'b', '1m');
  run('add', 'c', '1m', 'some note');
  run('rm', '--all', '-y');
  const keys = () => Object.keys(db().tasks).sort();

  let h = JSON.parse(run('history', '--json').out);
  assert.deepEqual(h.undo.map((e) => e.command), ['tmr rm --all -y', 'tmr add c 1m "some note"', 'tmr add b 1m']);

  assert.match(run('undo').out, /Undid tmr rm --all -y/);
  assert.deepEqual(keys(), ['a', 'b', 'c']);
  run('undo'); // repeated undo keeps going back
  assert.deepEqual(keys(), ['a', 'b']);
  assert.match(run('undo', '5').out, /Undid tmr add b 1m/); // stops at the oldest change it has
  assert.deepEqual(keys(), ['a']);
  assert.match(run('undo').err, /Nothing to undo/);

  assert.match(run('redo', '2').out, /Redid tmr add b 1m[\s\S]*Redid tmr add c 1m/);
  assert.deepEqual(keys(), ['a', 'b', 'c']);
  h = JSON.parse(run('history', '--json').out);
  assert.equal(h.redo.length, 1);

  run('add', 'd', '1m'); // a new change drops what was left to redo
  assert.match(run('redo').err, /Nothing to redo/);
  assert.deepEqual(keys(), ['a', 'b', 'c', 'd']);
  assert.match(run('undo', 'x').err, /not a number/);

  // Snapshots are private, and the index only names files inside the history folder.
  const files = fs.readdirSync(path.join(home, 'history'));
  assert.ok(files.includes('index.json'));
  if (process.platform !== 'win32') {
    for (const f of files) assert.equal(fs.statSync(path.join(home, 'history', f)).mode & 0o077, 0);
  }
});

test('undo keeps at most HISTORY_SIZE changes', async () => {
  const { home } = setup();
  const prev = process.env.TMR_HOME;
  process.env.TMR_HOME = home;
  try {
    const store = await import('../src/store.js');
    const db = store.load();
    for (let i = 0; i < store.HISTORY_SIZE + 5; i++) {
      db.tasks[`t-${i}`] = { key: `task ${i}`, id: null, description: '', createdAt: new Date().toISOString(), finishedAt: null, due: null, estimate: null, sessions: [], adjustments: [] };
      store.save(db, { command: `change ${i}` });
    }
    const h = store.readHistory();
    assert.equal(h.undo.length, store.HISTORY_SIZE);
    assert.equal(fs.readdirSync(path.join(home, 'history')).length, store.HISTORY_SIZE + 1); // + index.json
  } finally {
    process.env.TMR_HOME = prev;
  }
});

test('data from before the history: undo falls back to db.json.bak', () => {
  const { run, db, home } = setup();
  run('add', 'a', '1m');
  run('add', 'b', '1m');
  fs.rmSync(path.join(home, 'history'), { recursive: true });
  run('undo');
  assert.deepEqual(Object.keys(db().tasks), ['a']);
});

test('status --short and --json', () => {
  const { run } = setup();
  assert.equal(run('status', '--short').out, '');
  run('start', 'Deep Work');
  run('start', 'other');
  assert.match(run('st', '--short').out, /^● (Deep Work|other) 00:00:0\d \+1\n$/);
  const json = JSON.parse(run('st', '--json').out);
  assert.equal(json.tasks.length, 2);
  assert.equal(json.tasks[0].status, 'running');
  assert.equal(json.today.tasks, 2);
  assert.match(run('st', '--json', '--short').err, /only one of/);
});

test('task names are trimmed and validated', () => {
  const { run, db } = setup();
  run('start', '  Deep   Work ');
  assert.deepEqual(Object.keys(db().tasks), ['Deep Work']);
  assert.match(run('pause', 'deep work').out, /Paused\s+Deep Work/);
  assert.match(run('start', '   ').err, /cannot be empty/);
  assert.match(run('add', 'x', '0').err, /greater than zero/);
});

test('bad data files fail safely', () => {
  const { home, run } = setup();
  const file = path.join(home, 'db.json');
  fs.writeFileSync(file, 'not json');
  let r = run('report');
  assert.equal(r.code, 1);
  assert.match(r.err, /not valid JSON[\s\S]*tmr undo/);
  fs.writeFileSync(file, JSON.stringify({ version: 99, tasks: {} }));
  assert.match(run('report').err, /newer version of tmr/);
  // Malformed entries are repaired rather than crashing.
  fs.writeFileSync(file, JSON.stringify({ tasks: { t: { sessions: [{ start: 'nope' }, { start: '2026-01-01T10:00:00Z', end: '2026-01-01T11:00:00Z' }] } } }));
  r = run('log', 't');
  assert.equal(r.code, 0);
  assert.match(r.out, /Total 01h 00m 00s/);
});

test('data file is private to the user', { skip: process.platform === 'win32' }, () => {
  const { home, run } = setup();
  run('add', 'a', '1m');
  assert.equal(fs.statSync(path.join(home, 'db.json')).mode & 0o777, 0o600);
});

/** Run a --watch command until it has drawn `frames` screens, then stop it. */
function watchFrames(home, args, frames = 2) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, [BIN, ...args], { env: { ...process.env, TMR_HOME: home, NO_COLOR: '1' } });
    let out = '';
    const timer = setTimeout(() => {
      child.kill('SIGKILL');
      reject(new Error(`watch did not draw ${frames} frames:\n${out}`));
    }, 5000);
    child.stdout.on('data', (d) => {
      out += d;
      // Each frame starts at the top (ESC[H) and ends clearing below (ESC[J).
      const screens = out.split('\x1b[H').slice(1);
      if (screens.length > frames || (screens.length === frames && out.endsWith('\x1b[J'))) {
        clearTimeout(timer);
        child.kill('SIGTERM');
        resolve(screens.slice(0, frames));
      }
    });
  });
}

test('report --watch and log --watch redraw live and pick up changes from other runs', async () => {
  const { home, run } = setup();
  run('start', 'api', '--at', '30m');

  const [first] = await watchFrames(home, ['report', '--watch']);
  assert.match(first, /● running\s+│ api/);
  assert.match(first, /Watching · Ctrl\+C to quit/);

  const frames = await watchFrames(home, ['log', 'api', '-w']);
  assert.match(frames[0], /api\s+● running/);
  assert.match(frames[0], /now\s+│\s+00h 30m 0\ds/);

  run('pause', 'api');
  const [paused] = await watchFrames(home, ['r', '-W', '-s', 'paused'], 1);
  assert.match(paused, /‖ paused\s+│ api/);
});

test('live views draw on the alternate screen and print the last frame once on quit', async () => {
  const { home, run } = setup();
  run('start', 'api');
  const child = spawn(process.execPath, [BIN, 'r', '-W'], { env: { ...process.env, TMR_HOME: home, NO_COLOR: '1' } });
  let out = '';
  child.stdout.on('data', (d) => (out += d));
  try {
    for (let i = 0; i < 50 && !out.includes('\x1b[J'); i++) await new Promise((r) => setTimeout(r, 100));
  } finally {
    child.kill('SIGTERM');
  }
  await new Promise((r) => (child.exitCode != null ? r(null) : child.on('exit', r)));
  assert.ok(out.startsWith('\x1b[?1049h'), 'switches to the alternate screen'); // redraws never reach the scrollback
  const [live, after] = out.split('\x1b[?1049l');
  assert.match(live, /│ api/);
  // On Windows, kill() ends the process without running its signal handler (a real Ctrl+C does run it).
  if (process.platform !== 'win32') {
    assert.equal(after.match(/│ api/g)?.length, 1); // back on the normal screen: the last frame, once
    assert.doesNotMatch(after, /Watching/);
  }
});

test('log --watch on an unknown task fails instead of watching', () => {
  const { run } = setup();
  run('start', 'api');
  const r = run('log', 'nope', '-w');
  assert.equal(r.code, 1);
  assert.match(r.err, /nope/);
  assert.doesNotMatch(r.out, /Watching/);
});

test('resume --all brings back exactly the tasks paused together', () => {
  const { run } = setup();
  run('start', 'old', '--at', '2h');
  run('pause', 'old', '--at', '1h'); // an earlier, separate pause
  for (const t of ['a', 'b', 'c']) run('start', t, '--at', '20m');
  run('pause', '--at', '10m'); // pauses a, b, c at the same moment

  const out = run('resume', '--all').out;
  for (const t of ['a', 'b', 'c']) assert.match(out, new RegExp(`Resumed\\s+${t}`));
  assert.doesNotMatch(out, /old/);
  assert.match(run('report', '-s', 'running').out, /3 tasks · ● 3 running/);
  assert.match(run('report', '-s', 'paused').out, /‖ paused\s+│ old/);

  assert.equal(run('up', 'a', '--all').code, 1); // a task and --all is ambiguous

  run('config', 'exclusive', 'true');
  run('pause');
  const r = run('up', '-A');
  assert.equal(r.code, 1);
  assert.match(r.err, /Exclusive mode/);
});

test('delete by range matches tasks that started in it, never older ones', () => {
  // Every step must give the same result at any time of day (CI runs around midnight UTC too).
  const { home, run, db } = setup();
  run('start', 'long-running', '--at', '3h'); // started 3h ago, still running
  run('start', 'fresh', '--at', '90m');
  run('add', 'old', '1h');
  // Backdate "old" to 40 days ago, then work on it again now.
  const data = db();
  const past = new Date(Date.now() - 40 * 86_400_000).toISOString();
  data.tasks.old.createdAt = past;
  data.tasks.old.adjustments[0].at = past;
  fs.writeFileSync(path.join(home, 'db.json'), JSON.stringify(data));
  run('start', 'old');

  // Only "fresh" started in the last 2h; the other two merely ran in it.
  assert.match(run('rm', '--last', '2h', '-y').out, /Deleted 1 task/);
  assert.deepEqual(Object.keys(db().tasks).sort(), ['long-running', 'old']);

  assert.match(run('undo').out, /./); // brings "fresh" back
  assert.ok(db().tasks.fresh);

  // --today must not catch "old", even though it ran today
  run('rm', 'fresh', '-y');
  run('rm', 'long-running', '-y');
  run('start', 'brand-new');
  assert.match(run('rm', '--today', '-y').out, /Deleted 1 task/);
  assert.deepEqual(Object.keys(db().tasks), ['old']);

  assert.equal(run('rm', '--since', '10:00', '--until', '9:00', '-y').code, 1); // backwards range
  assert.equal(run('rm', '--today', '--month', '-y').code, 1); // two ranges at once
});

test('--since/--until accept times, --last and --month filter reports', () => {
  const { run } = setup();
  run('start', 'api', '--at', '2h');
  run('pause', 'api', '--at', '1h');
  assert.match(run('report', '--last', '30m').out, /No tasks matching last 30m/);
  assert.match(run('report', '--last', '90m').out, /api[\s\S]*Total 00h (29m 5\d|30m 0\d)s/);
  assert.match(run('report', '--month').out, /api/);
  assert.match(run('report', '--since', '90m').out, /Total 00h (29m 5\d|30m 0\d)s/);
});

test('new creates an idle task that start then starts', () => {
  const { run, db } = setup();
  const out = run('new', 'Redis Task', 'caching', 'layer').out;
  assert.match(out, /Created\s+.*Redis Task/);
  const t = db().tasks['Redis Task'];
  assert.equal(t.description, 'caching layer');
  assert.equal(t.sessions.length, 0);
  assert.match(run('report').out, /○ idle\s+│ Redis Task\s+│ caching layer[\s\S]*00h 00m 00s/);
  assert.doesNotMatch(run().out, /Redis Task/); // status shows only running/paused

  // already exists, whatever the case
  const dup = run('n', 'redis task');
  assert.equal(dup.code, 1);
  assert.match(dup.err, /"Redis Task" already exists \(idle\)/);

  assert.match(run('start', 'redis task').out, /Started\s+.*Redis Task/);
  assert.match(run('report').out, /● running\s+│ Redis Task\s+│ caching layer/);
  assert.equal(run('create').code, 1); // name required
});

test('start --all starts every paused and idle task, never finished ones', () => {
  const { run } = setup();
  run('start', 'paused-one', '--at', '1h');
  run('pause', 'paused-one');
  run('new', 'idle-one');
  run('start', 'done', '--at', '1h');
  run('finish', 'done');
  run('start', 'already-running');

  const out = run('start', '--all').out;
  assert.match(out, /Resumed\s+.*paused-one/);
  assert.match(out, /Started\s+.*idle-one/);
  assert.doesNotMatch(out, /done|already-running/);
  assert.match(run('report').out, /4 tasks · ● 3 running · ✔ 1 finished/);

  const none = run('s', '-A');
  assert.equal(none.code, 1);
  assert.match(none.err, /Nothing to start/);

  assert.equal(run('start', 'x', '--all').code, 1); // a task and --all is ambiguous
  assert.equal(run('start', '--all', '-x').code, 1); // conflicting flags
  assert.match(run('start').err, /Missing arguments[\s\S]*--all/);

  run('pause');
  run('config', 'exclusive', 'true');
  const ex = run('start', '--all');
  assert.equal(ex.code, 1);
  assert.match(ex.err, /Exclusive mode/);
});

test('tasks get short ids (t1, t2…) usable wherever a name is', () => {
  const { run, db } = setup();
  run('new', 'alpha');
  run('start', 'beta');
  run('new', 'gamma');
  assert.deepEqual(Object.values(db().tasks).map((t) => [t.key, t.id]), [['alpha', 1], ['beta', 2], ['gamma', 3]]);
  assert.equal(db().nextId, 4);

  assert.match(run('report').out, /║ t1 │ ○ idle\s+│ alpha/);
  assert.match(run().out, /t2\s+● running\s+beta/);

  assert.match(run('start', 't1').out, /Started\s+alpha \(t1\)/);
  assert.match(run('pause', 'T1').out, /Paused\s+alpha \(t1\)/); // case-insensitive
  assert.match(run('up', 't1').out, /Resumed\s+alpha \(t1\)/);
  assert.match(run('add', 't3', '15m').out, /Added 15m 00s to gamma \(t3\)/);
  assert.match(run('log', 't3').out, /^t3\s+gamma/);
  assert.match(run('finish', 't2').out, /beta/);
  assert.match(run('rename', 't3', 'delta').out, /delta \(t3\)/);
  assert.equal(JSON.parse(run('export').out).find((t) => t.key === 'delta').id, 't3');

  // ids are never reused, even after a delete
  run('rm', 't3', '-y');
  run('new', 'epsilon');
  assert.equal(db().tasks.epsilon.id, 4);

  // names that look like ids are reserved
  const bad = run('new', 't9');
  assert.equal(bad.code, 1);
  assert.match(bad.err, /reserved for task ids/);
  assert.match(run('pause', 't99').err, /No task has the id "t99"/);
  assert.match(run('new', 't1').err, /"alpha" already exists/);
});

test('an old data file without ids gets them, oldest task first', () => {
  const { home, run, db } = setup();
  const task = (key, createdAt) => ({ key, description: '', createdAt, finishedAt: null, sessions: [], adjustments: [] });
  fs.mkdirSync(home, { recursive: true });
  fs.writeFileSync(path.join(home, 'db.json'), JSON.stringify({
    version: 1,
    tasks: { newer: task('newer', '2026-11-20T10:00:00.000Z'), older: task('older', '2026-11-01T10:00:00.000Z') },
  }));
  const report = run('report').out;
  assert.match(report, /║ t1 │ ○ idle\s+│ older/);
  assert.match(report, /║ t2 │ ○ idle\s+│ newer/);
  run('new', 'third');
  const data = db();
  assert.equal(data.version, 3);
  assert.deepEqual([data.tasks.older.id, data.tasks.newer.id, data.tasks.third.id], [1, 2, 3]);
});

test('add / sub --all change every unfinished task, all or nothing', () => {
  const { run, db } = setup();
  run('start', 'a', '--at', '1h');
  run('add', 'b', '20m');
  run('start', 'done', '--at', '1h');
  run('finish', 'done');

  const out = run('add', '--all', '30m', 'stand', 'up').out;
  assert.match(out, /Added 30m 00s to a \(t1\)/);
  assert.match(out, /Added 30m 00s to b \(t2\)/);
  assert.doesNotMatch(out, /done/);
  assert.match(out, /2 tasks changed/);
  assert.equal(db().tasks.b.adjustments.at(-1).note, 'stand up');

  // b has 50m: subtracting 1h from everyone must fail and change nothing
  const before = JSON.stringify(db());
  const r = run('sub', '-A', '1h');
  assert.equal(r.code, 1);
  assert.match(r.err, /b \(t2\) has 50m[\s\S]*Nothing was changed/);
  assert.equal(JSON.stringify(db()), before);

  assert.match(run('sub', '-A', '10m', '-s', 'finished').out, /Subtracted 10m 00s from done \(t3\)[\s\S]*1 task changed/);
  assert.match(run('add', '--all', 'b', '5m').err, /"b" is not a time/);
  assert.match(run('add', 'b', '5m', '-s', 'running').err, /only works together with --all/);
  assert.match(run('add', 'b').err, /Missing arguments/);
});

test('threshold highlights durations at or above it, on the number shown', () => {
  const { home, run } = setup();
  run('start', 'long', '--at', '2h');
  run('start', 'short', '--at', '10m');
  assert.doesNotMatch(run('report').out, /⚑/); // off by default

  assert.match(run('config', 'threshold', '1h').out, /threshold = "1h"/);
  const report = run('report').out;
  assert.match(report, /long[^\n]*0\ds ⚑/);
  assert.match(report, /short[^\n]*0\ds │/); // under the threshold: no marker
  assert.doesNotMatch(report, /short[^\n]*⚑/);
  assert.match(report, /long[^\n]*⚑ │\s+✔ reached/); // Missing column
  assert.match(run().out, /long[^\n]*⚑/); // status view
  assert.match(run('log', 'long').out, /Total 02h 00m 0\ds ⚑/);
  const json = JSON.parse(run('st', '--json').out);
  const over = Object.fromEntries(json.tasks.map((t) => [t.key, t.overThreshold]));
  assert.deepEqual(over, { long: true, short: false });

  // compared with the number shown: with --last 30m, "long" shows 30m, so no marker
  assert.doesNotMatch(run('report', '--last', '30m').out, /⚑/);

  // red when color is on
  const colored = spawnSync(process.execPath, [BIN, 'report', '--color'], { env: { ...process.env, TMR_HOME: home }, encoding: 'utf8' }).stdout;
  assert.match(colored, /\x1b\[31m02h 00m 0\ds ⚑\x1b\[39m/); // red and flagged

  assert.match(run('config', 'threshold', '0').out, /threshold = ""/); // 0 turns it off
  assert.doesNotMatch(run('report').out, /⚑/);
  assert.equal(run('config', 'threshold', 'soon').code, 1);
});

test('changing the threshold shows up in a running live view', async () => {
  const { home, run } = setup();
  run('start', 'api', '--at', '2h');
  const child = spawn(process.execPath, [BIN, 'st', '-w'], { env: { ...process.env, TMR_HOME: home, NO_COLOR: '1' } });
  let out = '';
  child.stdout.on('data', (d) => (out += d));
  const frames = () => out.split('\x1b[H').slice(1);
  const until = async (cond) => {
    for (let i = 0; i < 50 && !cond(); i++) await new Promise((r) => setTimeout(r, 100));
  };
  try {
    await until(() => frames().length >= 1);
    assert.doesNotMatch(frames()[0], /⚑/);
    run('config', 'threshold', '1h'); // set while the view is open
    await until(() => /⚑/.test(frames().at(-1) ?? ''));
    assert.match(frames().at(-1), /api[^\n]*⚑/);
  } finally {
    child.kill('SIGTERM'); // never leave it running, even when an assertion fails
  }
});

test('log and exports show when a task first started and was last paused', () => {
  const { run, db } = setup();
  run('new', 'idle-one');
  run('start', 'api', '--at', '2h');
  run('pause', 'api', '--at', '90m');
  run('start', 'api', '--at', '30m'); // running again, so the last pause was 90m ago

  assert.match(run('log', 'idle-one').out, /not started yet/);
  const head = run('log', 'api').out.split('\n')[1];
  assert.match(head, /first started \d\d\/\d\d \d\d:\d\d · last paused \d\d\/\d\d \d\d:\d\d · 2 sessions/);
  run('start', 'fresh');
  assert.match(run('log', 'fresh').out, /first started .* · never paused/);

  const api = db().tasks.api;
  const json = JSON.parse(run('export').out);
  const row = json.find((t) => t.key === 'api');
  assert.equal(row.firstStart, api.sessions[0].start);
  assert.equal(row.lastPause, api.sessions[0].end);
  assert.equal(json.find((t) => t.key === 'idle-one').firstStart, null);

  const csv = run('export', '-f', 'csv').out.trim().split('\n');
  assert.equal(csv[0], 'task,status,description,first_activity,last_activity,seconds,duration,id,first_start,last_pause,due,estimate_seconds,forecast,target_seconds,missing_seconds,tags');
  const apiLine = csv.find((l) => l.startsWith('api,'));
  assert.ok(apiLine.endsWith(`,t2,${api.sessions[0].start},${api.sessions[0].end},,,,,,`));
});

test('markdown export has ids, the threshold flag, and optional rate/round', () => {
  const { run } = setup();
  run('start', 'long', '--at', '2h');
  run('add', 'short', '10m');
  run('config', 'threshold', '1h');

  const md = run('export', '-f', 'md').out;
  assert.match(md, /^\| ID \| Status \| Task \| Description \| First start \| Last pause \| Duration \| Missing \|$/m);
  assert.match(md, /^\| t1 \| running \| long \|.*\| 02h 00m 0\ds ⚑ \| ✔ reached \|$/m);
  assert.match(md, /^\| t2 \| idle \| short \|.*\| 00h 10m 00s \| 50m 00s \|$/m);
  assert.match(md, /_target 1h per task, ⚑ = reached_/);

  const billed = run('export', '-f', 'md', '-s', 'idle', '--rate', '60', '--round', '15m').out;
  assert.match(billed, /\| Duration \| Amount \|/);
  assert.match(billed, /\| t2 \| idle \| short \|.*\| 00h 15m 00s \| \$15\.00 \|/);
  assert.match(billed, /\*\*Total\*\* \| \*\*00h 15m 00s\*\* \| \*\*\$15\.00\*\*/);
  assert.match(run('export', '-f', 'csv', '--rate', '60', '-s', 'idle').out, /,amount\n[\s\S]*,10\.00$/m);
  assert.equal(JSON.parse(run('export', '--rate', '60', '-s', 'idle').out)[0].amount, 10);
});

test('report shows first start and last pause, always with the date', () => {
  const { home, run, db } = setup();
  run('start', 'api', '--at', '20m');
  run('pause', 'api', '--at', '10m');
  run('new', 'later');
  run('start', 'old', '--at', '1h');
  run('pause', 'old');
  // Move "old" to three days ago.
  const data = db();
  const shift = (iso) => new Date(Date.parse(iso) - 3 * 86_400_000).toISOString();
  const s = data.tasks.old.sessions[0];
  [s.start, s.end, data.tasks.old.createdAt] = [shift(s.start), shift(s.end), shift(data.tasks.old.createdAt)];
  fs.writeFileSync(path.join(home, 'db.json'), JSON.stringify(data));

  const out = run('report').out;
  assert.match(out, /│ First start │ Last pause\s+│/);
  // today and days ago look the same: date + hour
  assert.match(out, /│ api\s+│ —\s+│ \d\d\/\d\d \d\d:\d\d │ \d\d\/\d\d \d\d:\d\d │/);
  assert.match(out, /│ old\s+│ —\s+│ \d\d\/\d\d \d\d:\d\d │ \d\d\/\d\d \d\d:\d\d │/);
  assert.match(out, /│ later\s+│ —\s+│\s+—\s+│\s+—\s+│/); // never started
});

test('report draws a line between unfinished and finished tasks', () => {
  const { run } = setup();
  const separators = (out) => out.split('\n').filter((l) => l.startsWith('╟') && l.includes('┼')).length; // header line counts as 1
  run('start', 'done', '--at', '1h');
  run('finish', 'done');
  assert.equal(separators(run('report').out), 1); // only finished tasks: no extra line

  run('start', 'api');
  run('new', 'later');
  const out = run('report').out;
  assert.equal(separators(out), 2);
  assert.match(out, /later[^\n]*\n╟─+┼[^\n]*\n║\s+t1 │ ✔ finished │ done/); // right before the first finished task

  assert.equal(separators(run('report', '--sort', 'name').out), 1); // mixed order: no line
  assert.equal(separators(run('report', '-s', 'running').out), 1); // nothing finished shown: no line
});

test('deadlines and targets forecast whether tasks fit, earliest deadline first', () => {
  const { run, db } = setup();
  const later = (h) => new Date(Date.now() + h * 3_600_000);
  const at = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;

  assert.match(run('new', 'api', '--due', at(later(5)), '--target', '3h').out, /Forecast: 3h 00m missing · 4h 5\dm left · ✔ fits/);
  // 3h of api comes first, so docs (4h, due in 6h) is short by about 1h.
  assert.match(run('new', 'docs', '--due', at(later(6)), '--estimate', '4h') /* older flag name still works */.out, /⚑ won't fit: tasks due first need 3h 00m/);
  const t = Object.values(db().tasks).find((x) => x.key === 'docs');
  assert.equal(t.estimate, 4 * 3_600_000);
  assert.ok(t.due);

  run('add', 'api', '90m'); // only 1h30m of api left: docs fits now
  assert.match(run('due', 'docs').out, /✔ fits/);

  run('new', 'bug');
  assert.match(run('due', 'bug', '2h').out, /due .* \(in (1h 59m|2h 00m)\)[\s\S]*(1h 59m|2h 00m) left · no target[\s\S]*tmr target t3/);
  run('start', 'late');
  run('due', 'late', at(new Date(Date.now() - 3_600_000)));
  run('target', 'late', '30m');

  const r = run('report').out;
  assert.match(r, /Missing │\s+Due\s+│\s+Left │ Forecast/);
  assert.match(r, /late\s+│.*│\s+(29m 5\ds|30m 00s) of 30m │ .* │\s+— │ ⚑ overdue (59m|1h 00m)/);
  assert.match(r, /⚑ \d deadlines? at risk/);
  assert.match(run().out, /due .* · ⚑ overdue/); // status
  assert.match(run('log', 'api').out, /target 3h 00m · 1h 30m missing · \d+h \d\dm left · ✔ fits/);

  const json = JSON.parse(run('export').out);
  assert.equal(json.find((x) => x.key === 'late').forecast, 'overdue');
  assert.equal(json.find((x) => x.key === 'api').estimateSeconds, 3 * 3600);
  assert.equal(JSON.parse(run('st', '--json').out).tasks[0].forecast, 'overdue');
  assert.match(run('export', '-f', 'md').out, /\| Missing \| Due \| Left \| Forecast \|/);

  run('due', 'late', '--clear');
  run('est', 'late', '--clear');
  assert.equal(Object.values(db().tasks).find((x) => x.key === 'late').due, null);
  assert.doesNotMatch(run('report', 'late').out, /Forecast/); // no planned task shown, no columns

  assert.equal(run('due', 'api', 'banana').code, 1);
  assert.equal(run('est', 'api', '0').code, 1);
  assert.equal(run('new', 'x', '--due', 'nope').code, 1);
  assert.equal(Object.values(db().tasks).some((x) => x.key === 'x'), false);
});

/** Each task's verdict, from `tmr due` (the list) and from `tmr due <task>`: they must agree. */
function verdicts(run, keys) {
  const list = run('due').out;
  return keys.map((k) => {
    const fromList = list.match(new RegExp(`^\\s+t\\d+\\s+${k}\\s.*?((?:✔|⚑) .*?)\\s*$`, 'm'))?.[1];
    const single = run('due', k).out.match(/Forecast: .* · ((?:✔|⚑) .*?)\s*$/m)?.[1];
    assert.equal(single, fromList, `${k}: tmr due ${k} and tmr due disagree`);
    return fromList;
  });
}

test('forecast: tasks running together fit side by side (parallel auto)', () => {
  const { run } = setup();
  run('config', 'threshold', '6h');
  // Four timers running at once (exclusive is off), each 4h short of 6h, all due in 7h.
  for (const k of ['ta', 'tb', 'tc', 'td']) run('start', k, '--at', '2h');
  run('due', '--all', '7h');
  const v = verdicts(run, ['ta', 'tb', 'tc', 'td']);
  assert.deepEqual(v, ['✔ fits', '✔ fits', '✔ fits', '✔ fits']);
  const list = run('due').out;
  assert.doesNotMatch(list, /at risk/);
  assert.match(list, /Forecast works 4 tasks at once \(the timers running now\)/);
  assert.match(run('report').out, /Forecast works 4 tasks at once/);
  assert.doesNotMatch(run('report').out, /at risk/);
});

test('forecast: parallel 2 runs four tasks in two lanes', () => {
  const { run } = setup();
  run('config', 'threshold', '6h');
  for (const k of ['ta', 'tb', 'tc', 'td']) run('start', k, '--at', '2h');
  run('due', '--all', '7h');
  assert.match(run('config', 'parallel', '2').out, /parallel = "2"/);
  const v = verdicts(run, ['ta', 'tb', 'tc', 'td']);
  assert.deepEqual(v.slice(0, 2), ['✔ fits', '✔ fits']);
  // The other two wait for a lane: 4h queued ahead of 4h needed, with 7h left. The message says why.
  for (const x of v.slice(2)) assert.match(x, /^⚑ won't fit: tasks due first need (3h 59m|4h 00m) \(2 at once\)$/);
  assert.match(run('due').out, /⚑ 2 deadlines at risk · Forecast works 2 tasks at once$/m);
  assert.equal(run('config', 'parallel', '0').code, 1);
  assert.equal(run('config', 'parallel', 'two').code, 1);
  assert.match(run('config', 'parallel', 'AUTO').out, /parallel = "auto"/);
});

test('forecast: one task at a time by default, as before', () => {
  const { run } = setup();
  run('config', 'threshold', '6h');
  // Not running together (none running): auto means one lane, earliest deadline first.
  for (const k of ['ta', 'tb', 'tc', 'td']) run('new', k);
  run('due', '--all', '13h');
  const v = verdicts(run, ['ta', 'tb', 'tc', 'td']);
  assert.equal(v[0], '✔ fits');
  assert.equal(v[1], '✔ fits'); // 6h + 6h of 13h
  assert.match(v[2], /^⚑ won't fit: tasks due first need 12h 00m \(one at a time\)$/);
  assert.match(v[3], /^⚑ won't fit: tasks due first need 18h 00m \(one at a time\)$/);
  assert.match(run('due').out, /Forecast works one task at a time · several at once\? tmr config parallel 2/);

  // parallel 1 keeps one lane even with several timers running.
  const two = setup();
  two.run('config', 'threshold', '6h');
  two.run('config', 'parallel', '1');
  for (const k of ['ta', 'tb']) two.run('start', k, '--at', '2h');
  two.run('due', '--all', '7h');
  const [a, b] = verdicts(two.run, ['ta', 'tb']);
  assert.equal(a, '✔ fits');
  assert.match(b, /^⚑ won't fit: tasks due first need (3h 59m|4h 00m) \(one at a time\)$/);
  assert.match(two.run('due').out, /Forecast works one task at a time \(parallel 1\)/);
});

test('workHours limits the time a forecast counts', () => {
  const { run } = setup();
  run('config', 'workHours', '9:00-18:00');
  assert.match(run('config', 'workHours').out, /09:00-18:00/);
  assert.equal(run('config', 'workHours', '18:00-9:00').code, 1);
  run('new', 'api', '--due', '3d', '--target', '30h'); // 72h away, but at most 27 working hours
  assert.match(run('report').out, /⚑ won't fit \(.* short\)[\s\S]*Left counts 09:00-18:00 each day/);
  run('config', 'workHours', '--unset');
  assert.match(run('report').out, /✔ fits/);
});

test('due / target --all set every unfinished task; no task lists them', () => {
  const { run, db } = setup();
  assert.match(run('due').out, /No deadlines or targets yet/);
  run('new', 'a');
  run('start', 'b');
  run('start', 'c');
  run('finish', 'c');

  const out = run('due', '--all', 'tomorrow 18:00').out;
  assert.match(out, /2 tasks due /);
  assert.match(out, /t1\s+a\s+.*left · no target/);
  assert.match(out, /tmr undo reverts all of them/);
  const tasks = Object.values(db().tasks);
  assert.ok(tasks.find((t) => t.key === 'a').due);
  assert.equal(tasks.find((t) => t.key === 'c').due, null); // finished stays out

  run('target', '-A', '2h', '-s', 'idle');
  assert.equal(Object.values(db().tasks).find((t) => t.key === 'a').estimate, 2 * 3_600_000);
  assert.equal(Object.values(db().tasks).find((t) => t.key === 'b').estimate, null);

  const list = run('due').out;
  assert.match(list, /t1\s+a\s+.*2h 00m missing\s+(\d+d \d\dh|\d+h \d\dm) left\s+✔ fits/); // over a day away before 18:00
  assert.match(list, /t2\s+b\s+.*no target/);

  assert.equal(run('due', '-A', 'banana').code, 1); // bad input changes nothing
  assert.ok(Object.values(db().tasks).find((t) => t.key === 'a').due);
  assert.match(run('due', '-s', 'idle').err, /only works together with --all/);
  assert.match(run('due', '--clear').err, /--all/);

  run('due', '-A', '--clear');
  assert.equal(Object.values(db().tasks).filter((t) => t.due).length, 0);
});

test('the threshold is the target of every task; target overrides it for one', () => {
  const { run, db } = setup();
  run('config', 'threshold', '8h');
  run('add', 'api', '5h');
  run('new', 'big', '--due', '20h');
  run('add', 'big', '3h');
  run('add', 'done', '9h');

  let r = run('report').out;
  assert.match(r, /api\s+│.*│\s+05h 00m 00s │\s+3h 00m │/); // 8h - 5h
  assert.match(r, /done\s+│.*│ 09h 00m 00s ⚑ │\s+✔ reached │/);
  assert.match(r, /big\s+│.*│\s+5h 00m │ .* │\s+(19h 59m|20h 00m) │ ✔ fits/); // the forecast uses the 5h missing
  assert.match(r, /target 8h per task/);

  assert.match(run('target', 'big', '12h').out, /own target 12h 00m · tracked 3h 00m · missing 9h 00m of 12h/);
  assert.equal(Object.values(db().tasks).find((t) => t.key === 'big').estimate, 12 * 3_600_000);
  r = run('report').out;
  assert.match(r, /big\s+│.*│\s+03h 00m 00s │ 9h 00m of 12h │/);
  assert.match(run('target', 'api').out, /uses the threshold \(8h\)/);
  assert.match(run('target', 'big', '--clear').out, /uses the threshold \(8h\) again/);

  run('config', 'threshold', '--unset');
  r = run('report').out;
  assert.doesNotMatch(r, /Missing/); // no target anywhere: no column
  assert.match(r, /Forecast/); // big still has a deadline
});

test('forecast: Left column, why a task will not fit, done and overdue tasks never block others', () => {
  const { run } = setup();
  run('config', 'threshold', '8h');
  run('new', 'docs', '--due', '2h');
  run('add', 'docs', '8h30m'); // target reached: needs no more time
  run('new', 'api', '--due', '5h');
  run('add', 'api', '2h'); // 6h missing, 5h left: 1h short on its own
  run('new', 'web', '--due', '6h', '--target', '2h'); // fits alone, but api comes first
  run('new', 'big', '--due', '20h', '--target', '12h');
  run('add', 'big', '3h'); // 6h + 2h + 9h = 17h < 20h
  run('start', 'late');
  const d = new Date(Date.now() - 2 * 3_600_000); // a deadline 2h ago
  run('due', 'late', `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`);

  const r = run('report').out;
  assert.match(r, /docs\s+│.*│\s+(1h 59m|2h 00m) │ ✔ fits/);
  assert.match(r, /api\s+│.*│\s+(4h 59m|5h 00m) │ ⚑ won't fit \((59m|1h 00m) short\)/);
  assert.match(r, /web\s+│.*│\s+(5h 59m|6h 00m) │ ⚑ won't fit: tasks due first need 6h 00m/);
  assert.match(r, /big\s+│.*│ ✔ fits/); // the overdue task's 8h doesn't count against it
  assert.match(r, /late\s+│.*│\s+— │ ⚑ overdue/);
  assert.match(r, /⚑ 3 deadlines at risk/);
});

test('narrow terminals: nothing wraps, nothing is lost', () => {
  const { run, runWith } = setup();
  run('config', 'threshold', '6h');
  run('new', 'Factory Game', 'conveyor belts and power', '--due', '3d', '+clientA');
  run('start', 'Traffic Sim', 'lanes', '--at', '30m');
  run('start', 'Supercalifragilistic task name');
  const widest = (out) => Math.max(...out.split('\n').map((l) => [...l].length));
  // Every word of every cell, as shown on a wide screen (borders and the live seconds aside).
  const words = (out) =>
    new Set(
      out
        .replace(/[║│╔╗╚╝╟╢╤╧┼┴═─↳·]/g, ' ')
        .replace(/\d\dh \d\dm \d\ds/g, ' ')
        .split(/\s+/)
        .filter((x) => x.length > 1),
    );

  const wide = runWith({ COLUMNS: '250' }, 'report').out;
  assert.match(wide, /First start/);
  assert.doesNotMatch(wide, /↳/);
  const want = [...words(wide)].filter((x) => !['ID', 'Status', 'First', 'start', 'Last', 'pause', 'Due', 'Left', 'Forecast', 'Missing', 'Description', 'Tags', 'Task', 'Duration'].includes(x));

  for (const cols of [100, 80, 60, 40]) {
    for (const args of [['report'], ['status', '-A'], ['due'], ['log', 'Factory Game']]) {
      const out = runWith({ COLUMNS: String(cols) }, ...args).out;
      assert.ok(widest(out) <= cols, `tmr ${args.join(' ')} at ${cols} columns is ${widest(out)} wide:\n${out}`);
    }
    const narrow = runWith({ COLUMNS: String(cols) }, 'report').out;
    const have = words(narrow);
    // A word wider than its column is split across lines, in order.
    assert.match(narrow, /Super/);
    const lost = want.filter((x) => x !== 'Supercalifragilistic' && !have.has(x));
    assert.deepEqual(lost, [], `at ${cols} columns the report lost ${lost.join(', ')}:\n${narrow}`);
  }

  // Too narrow for the table: records (Field │ value) in the same box, every field of every task.
  const narrow = runWith({ COLUMNS: '60' }, 'report').out;
  assert.match(narrow, /║ +Status │ ● running +║/);
  assert.match(narrow, /║ +Task │ Traffic Sim +║/);
  assert.match(narrow, /║ Description │ conveyor belts and power +║/);
  assert.match(narrow, /║ +Tags │ \+clientA +║/);
  assert.match(narrow, /║ +Forecast │ ✔ fits +║/);
  assert.match(narrow, /╟─+┼─+╢/); // a ruled line between tasks
  assert.match(narrow, /║ 3 tasks · ● 2 running · ○ 1 idle +Total/); // totals inside the box
  // A summary (one line per task) right above the totals, so a long list needs no scrolling back.
  const at = narrow.search(/║ +ID │ +│ Task +│/);
  assert.ok(at > narrow.lastIndexOf('Forecast │') && at < narrow.indexOf('║ 3 tasks'), 'summary sits between the records and the totals');
  const summary = narrow.slice(at).split('\n');
  assert.equal(summary.filter((l) => /^║ +t\d │ [●○] │ \S/.test(l)).length, 3); // one line per task
  assert.ok(summary.some((l) => /^║ +t\d │ ● │ Traffic Sim +│/.test(l)));
  const boxLines = narrow.split('\n').filter((l) => /^[║╔╟╚]/.test(l));
  assert.ok(boxLines.length > 10);
  assert.equal(new Set(boxLines.map((l) => [...l].length)).size, 1, 'every box line is the same width');
  assert.ok([...boxLines[0]].length <= 60);
  // A wide window keeps the table.
  assert.match(runWith({ COLUMNS: '250' }, 'report').out, /│ Traffic Sim/);

  // Piped output with no COLUMNS keeps every column.
  assert.match(run('report').out, /First start/);
});

// Real data files written by old releases (see test/fixtures/README.md). Every
// new version must read them, keep every second of tracked time, and undo back to them.
for (const version of ['1.0.0', '1.4.0', '1.9.0', '1.13.0']) {
  test(`reads data written by tmr ${version}`, () => {
    const { home, run, db } = setup();
    const fixture = fileURLToPath(new URL(`./fixtures/db-v${version}.json`, import.meta.url));
    const original = fs.readFileSync(fixture, 'utf8');
    fs.writeFileSync(path.join(home, 'db.json'), original);

    const raw = JSON.parse(original);
    const rows = JSON.parse(run('export').out);
    assert.equal(rows.length, Object.keys(raw.tasks).length);
    assert.deepEqual(rows.map((r) => r.id).sort(), ['t1', 't2', 't3', 't4']);
    const byKey = Object.fromEntries(rows.map((r) => [r.key, r]));
    assert.equal(byKey['Database Task'].status, 'paused');
    assert.equal(byKey['Database Task'].description, 'index tuning');
    assert.equal(byKey['Git Task'].status, 'idle');
    assert.equal(byKey['Redis Task'].status, 'finished');
    assert.equal(byKey['Running Task'].status, 'running');

    // Same seconds as the raw sessions and adjustments add up to.
    for (const [key, t] of Object.entries(raw.tasks)) {
      const sessions = t.sessions.reduce((s, x) => s + ((x.end ? Date.parse(x.end) : Date.now()) - Date.parse(x.start)), 0);
      const adjust = (t.adjustments ?? []).reduce((s, a) => s + a.ms, 0);
      const want = Math.floor((sessions + adjust) / 1000);
      assert.ok(Math.abs(byKey[key].seconds - want) <= 2, `${key}: ${byKey[key].seconds}s, expected ${want}s`);
    }

    for (const cmd of [['report'], ['status', '-A'], ['log', 'Database Task'], ['due'], ['export', '-f', 'csv'], ['export', '-f', 'md']]) {
      assert.equal(run(...cmd).code, 0, `tmr ${cmd.join(' ')}`);
    }

    // The first write upgrades the file; undo gives back the old file exactly.
    assert.equal(run('add', 'Git Task', '1m').code, 0);
    assert.equal(db().version, 3);
    assert.equal(run('undo').code, 0);
    assert.equal(fs.readFileSync(path.join(home, 'db.json'), 'utf8'), original);
  });
}

test('tags: +word on start/new, tag command, +tag filters, --by tag', () => {
  const { run, db } = setup();
  assert.match(run('start', 'api', 'REST work', '+clientA', '+billable', '--at', '2h').out, /\+clientA \+billable/);
  run('new', 'docs', '+ClientA'); // same tag, any case
  run('add', 'docs', '1h');
  run('start', 'web', '+clientB', '--at', '30m');
  run('add', 'misc', '20m');
  const tasks = () => Object.fromEntries(Object.values(db().tasks).map((t) => [t.key, t]));
  assert.equal(tasks().api.description, 'REST work');
  assert.deepEqual(tasks().api.tags, ['clientA', 'billable']);
  assert.deepEqual(tasks().docs.tags, ['ClientA']);
  assert.equal(db().version, 3);

  run('tag', 'misc', 'internal', 'ops');
  assert.deepEqual(tasks().misc.tags, ['internal', 'ops']);
  assert.match(run('tag', 'misc', 'internal').out, /already has \+internal/);
  run('tag', 'api', '-r', 'billable');
  assert.deepEqual(tasks().api.tags, ['clientA']);
  assert.match(run('tag', 'api', '-r', 'nope').err, /doesn't have \+nope/);
  run('tag', 'misc', '--clear');
  assert.deepEqual(tasks().misc.tags, []);
  assert.match(run('tag', 'misc', '+1bad').err, /Invalid tag/);
  run('start', 'api', '+late'); // already running: still adds the tag
  assert.deepEqual(tasks().api.tags, ['clientA', 'late']);

  const filtered = run('report', '+clienta').out;
  assert.match(filtered, /api/);
  assert.match(filtered, /docs/);
  assert.doesNotMatch(filtered, /web|misc/);
  assert.match(filtered, /Tags/);

  const byTag = run('tag').out;
  assert.match(byTag, /\+clientA\s+│\s+2 │.*│ 03h 00m 0\ds │\s+\d+% ║/);
  assert.match(byTag, /\(no tag\)\s+│\s+1 │/);
  assert.match(byTag, /several tags counts in each/);
  const noSecs = (x) => x.replace(/\d\dh \d\dm \d\ds/g, '');
  assert.equal(noSecs(run('report', '--by', 'tag').out), noSecs(byTag)); // same view
  assert.match(run('report', '--by', 'nope').err, /Unknown --by/);

  const json = JSON.parse(run('export').out);
  assert.deepEqual(json.find((r) => r.key === 'api').tags, ['clientA', 'late']);
  assert.match(run('export', '-f', 'csv').out.split('\n')[0], /,tags$/);
  assert.match(run('export', '-f', 'md').out, /\| Tags \|/);
  assert.deepEqual(JSON.parse(run('st', '--json').out).tasks.find((t) => t.key === 'api').tags, ['clientA', 'late']);
});

test('a file with tags is refused by versions that would drop them', () => {
  const { home, run } = setup();
  run('start', 'api', '+x');
  const data = JSON.parse(fs.readFileSync(path.join(home, 'db.json'), 'utf8'));
  data.version = 99;
  fs.writeFileSync(path.join(home, 'db.json'), JSON.stringify(data));
  assert.match(run('report').err, /newer version of tmr/);
});

test('sheet: hours per task and day, tags, weeks, exports', () => {
  const { run } = setup();
  run('start', 'api', '+clientA', '--at', '2026-11-03 09:00'); // Tuesday
  run('pause', '--at', '2026-11-03 12:30');
  run('start', 'api', '--at', '2026-11-05 22:00'); // over midnight: split across Thu and Fri
  run('pause', '--at', '2026-11-06 01:15');
  run('start', 'docs', '+clientA', '+clientB', '--at', '2026-11-04 10:00');
  run('pause', '--at', '2026-11-04 11:45');
  run('start', 'weekend', '--at', '2026-11-07 10:00'); // Saturday
  run('pause', '--at', '2026-11-07 10:30');
  const week = ['--since', '2026-11-02', '--until', '2026-11-08'];

  const out = run('sheet', ...week).out;
  assert.match(out, /Task\s+│ Mon 02\/11 │ Tue 03\/11 │ Wed 04\/11 │ Thu 05\/11 │ Fri 06\/11 │ Sat 07\/11 │ Total/);
  assert.doesNotMatch(out, /Sun 08\/11/); // an empty weekend day is left out
  assert.match(out, /api t1\s+│\s+· │\s+3:30 │\s+· │\s+2:00 │\s+1:15 │\s+· │\s+6:45 ║/);
  assert.match(out, /Total\s+│\s+· │\s+3:30 │\s+1:45 │\s+2:00 │\s+1:15 │\s+0:30 │\s+9:00 ║/);

  const tags = run('sheet', ...week, '--by', 'tag').out;
  assert.match(tags, /\+clientA\s+│.*│\s+8:30 ║/);
  assert.match(tags, /\+clientB\s+│.*│\s+1:45 ║/);
  assert.match(tags, /\(no tag\)\s+│.*│\s+0:30 ║/);
  assert.match(tags, /Total\s+│.*│\s+9:00 ║/); // each task once

  assert.match(run('sheet', '+clientB', ...week).out, /docs t2/);
  assert.doesNotMatch(run('sheet', '+clientB', ...week).out, /api/);

  const csv = run('sheet', ...week, '-f', 'csv').out.trim().split('\n');
  assert.equal(csv[0], 'task,id,tags,2026-11-02,2026-11-03,2026-11-04,2026-11-05,2026-11-06,2026-11-07,total_hours');
  assert.equal(csv[1], 'api,t1,+clientA,0.00,3.50,0.00,2.00,1.25,0.00,6.75');
  const json = JSON.parse(run('sheet', ...week, '--json').out);
  assert.equal(json.unit, 'day');
  assert.deepEqual(json.rows[0].seconds, [0, 12600, 0, 7200, 4500, 0]);
  assert.equal(json.totals.totalSeconds, 9 * 3600);
  assert.match(run('sheet', ...week, '-f', 'md').out, /\| \*\*Total\*\* \|/);

  const month = run('sheet', '--since', '2026-11-01', '--until', '2026-11-30').out;
  assert.match(month, /wk 01\/11 │ wk 02\/11 │ wk 09\/11/);
  assert.match(month, /one column per week/);
  assert.match(run('sheet', '--today').out, /No time tracked today/);
  assert.match(run('sheet', '-o', 'x.csv').err, /--output needs --format/);
});

test('edit: move a session start/end, delete sessions and adjustments, refuse overlaps', () => {
  const { run, db } = setup();
  run('start', 'api', '--at', '2026-11-03 09:00');
  run('pause', '--at', '2026-11-03 12:00');
  run('start', 'api', '--at', '2026-11-03 13:00');
  run('pause', '--at', '2026-11-03 17:00');
  run('start', 'api', '--at', '2026-11-03 22:00');
  run('pause', '--at', '2026-11-03 23:00');
  run('add', 'api', '30m', 'call');
  const s = () => Object.values(db().tasks)[0].sessions;
  assert.match(run('log', 'api').out, /║ a1 │/);

  run('edit', 'api', '1', '--start', '9:30'); // a clock time means the session's own day
  assert.equal(new Date(s()[0].start).getHours(), 9);
  assert.equal(new Date(s()[0].start).getMinutes(), 30);
  assert.equal(new Date(s()[0].start).getDate(), 3);
  run('edit', 'api', '3', '--end', '1:15'); // before its start: the next day
  assert.equal(new Date(s()[2].end).getDate(), 4);
  assert.equal(new Date(s()[2].end).getHours(), 1);
  assert.match(run('edit', 'api', '1', '--end', '14:00').err, /overlap session 2/);
  assert.match(run('edit', 'api', '2', '--start', '18:00').err, /end .* before it starts/);
  assert.match(run('edit', 'api', '7').err, /no session 7/);
  assert.match(run('edit', 'api', 'x').err, /Say which entry/);
  assert.match(run('edit', 'api', 'a1', '--start', '9:00').err, /no start or end/);

  run('edit', 'api', 'a1', '--delete');
  assert.equal(Object.values(db().tasks)[0].adjustments.length, 0);
  run('edit', 'api', '2', '--delete');
  assert.equal(s().length, 2);
  const total = JSON.parse(run('export').out)[0].seconds;
  assert.equal(total, (2.5 + 3.25) * 3600);
  run('undo');
  assert.equal(s().length, 3);
});

test('edit --end closes a running session; --at 18:00 means the most recent 18:00', () => {
  const { run, db } = setup();
  run('start', 'api', '--at', '2h');
  run('edit', 'api', '1', '--end', '1h');
  assert.match(run('st', '-A').out, /paused/);
  run('start', 'web', '--at', '30m');
  const ahead = new Date(Date.now() + 2 * 3_600_000);
  const hhmm = `${ahead.getHours()}:${String(ahead.getMinutes()).padStart(2, '0')}`;
  if (ahead.getDate() === new Date().getDate()) {
    // Later today: refused for a session started 30 min ago (that would be yesterday, before the start).
    assert.match(run('pause', 'web', '--at', hhmm).err, /before the session started/);
  }
  assert.ok(Object.values(db().tasks).find((t) => t.key === 'web').sessions[0].end == null);
});

test('warnAfter flags a timer left running, in status, report and start', () => {
  const { run } = setup();
  run('start', 'api', '--at', '13h');
  assert.match(run('st').out, /⚠ api has been running 13h 00m, since .*Forgot to pause\? tmr pause t1 --at/);
  assert.match(run('report').out, /⚠ 1 timer running over 12h without a pause/);
  assert.match(run('start', 'web').err, /⚠ api has been running/);
  run('config', 'warnAfter', '14h');
  assert.doesNotMatch(run('st').out, /⚠/);
  run('config', 'warnAfter', '');
  run('config', 'warnAfter', '1m');
  assert.match(run('st').out, /⚠ api/);
  assert.match(run('config', 'warnAfter', 'soon').err, /Invalid/);
});

test('help fits one screen; typos get suggestions; first run gets a welcome', () => {
  const { run, runWith } = setup();
  const help = run('--help').out.split('\n');
  assert.ok(help.length <= 45, `help is ${help.length} lines`);
  assert.match(help.join('\n'), /resume, up\s+Resume/);
  assert.ok(Math.max(...runWith({ COLUMNS: '80' }, '--help').out.split('\n').map((l) => [...l].length)) <= 80);

  assert.match(run().out, /Welcome to tmr/);
  run('add', 'api', '1h');
  assert.doesNotMatch(run().out, /Welcome/);

  assert.match(run('log', 'apo').err, /Did you mean "api" \(t1\)\?/);
  const started = run('start', 'apu');
  assert.match(started.out, /Started\s+apu/);
  assert.match(started.err, /New task "apu"\. Meant api \(t1\)\?/);
  assert.doesNotMatch(run('start', 'something-else').err, /Meant/);
  assert.match(run('stats').err, /Did you mean .*status/);
});

test('--json on report, log, due and config', () => {
  const { run } = setup();
  run('start', 'api', '+x', '--due', '3d', '--target', '2h');
  run('pause');
  run('add', 'api', '15m', 'call');
  const report = JSON.parse(run('report', '--json').out);
  assert.equal(report[0].key, 'api');
  assert.deepEqual(report[0].tags, ['x']);
  const log = JSON.parse(run('log', 'api', '--json').out);
  assert.equal(log.sessions[0].ref, '1');
  assert.equal(log.adjustments[0].ref, 'a1');
  assert.equal(log.adjustments[0].seconds, 900);
  const due = JSON.parse(run('due', '--json').out);
  assert.equal(due[0].forecast, 'on-track');
  assert.equal(due[0].targetSeconds, 7200);
  const cfg = JSON.parse(run('config', '--json').out);
  assert.equal(cfg.warnAfter, '12h');
  assert.match(cfg.dataFile, /db\.json$/);
  assert.match(run('report', '--json', '-W').err, /not both/);
});
