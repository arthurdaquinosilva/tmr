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
  const run = (...args) => {
    const r = spawnSync(process.execPath, [BIN, ...args], { env: { ...process.env, TMR_HOME: home, NO_COLOR: '1' }, encoding: 'utf8' });
    return { code: r.status, out: r.stdout, err: r.stderr };
  };
  const runAsync = (...args) =>
    new Promise((resolve) => {
      const child = spawn(process.execPath, [BIN, ...args], { env: { ...process.env, TMR_HOME: home, NO_COLOR: '1' } });
      child.on('close', (code) => resolve(code));
    });
  const db = () => JSON.parse(fs.readFileSync(path.join(home, 'db.json'), 'utf8'));
  return { home, run, runAsync, db };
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
  assert.match(out, /Total 00h 30m 0\ds/);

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

test('undo restores the previous version, and redo', () => {
  const { run, db } = setup();
  assert.match(run('undo').err, /Nothing to undo/);
  run('add', 'a', '1m');
  run('add', 'b', '1m');
  run('undo');
  assert.deepEqual(Object.keys(db().tasks), ['a']);
  run('undo');
  assert.deepEqual(Object.keys(db().tasks).sort(), ['a', 'b']);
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
      const screens = out.split('\x1b[H\x1b[2J').slice(1);
      if (screens.length > frames || (screens.length === frames && out.endsWith('quit\n'))) {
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

test('log --watch on an unknown task fails instead of watching', () => {
  const { run } = setup();
  run('start', 'api');
  const r = run('log', 'nope', '-w');
  assert.equal(r.code, 1);
  assert.match(r.err, /nope/);
  assert.doesNotMatch(r.out, /Watching/);
});
