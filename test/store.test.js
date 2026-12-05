import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawn } from 'node:child_process';

const home = fs.mkdtempSync(path.join(os.tmpdir(), 'tmr-store-'));
process.env.TMR_HOME = home;
const { withLock } = await import('../src/store.js');
const lock = path.join(home, 'db.json.lock');
const DEAD = 2 ** 22 + 12345; // no process has this pid
const age = (ms) => {
  const t = new Date(Date.now() - ms);
  fs.utimesSync(lock, t, t);
};

test('a lock left by a dead process is taken over once it is old', async () => {
  fs.writeFileSync(lock, String(DEAD));
  age(5000);
  let ran = false;
  await withLock(() => (ran = true), { timeout: 500 });
  assert.ok(ran);
  assert.ok(!fs.existsSync(lock)); // released afterwards
});

test('a fresh lock is never treated as stale, even with a dead pid', async () => {
  // Its owner may have just taken it: wait instead of stealing it.
  fs.writeFileSync(lock, String(DEAD));
  await assert.rejects(withLock(() => {}, { timeout: 300 }), /Another tmr process/);
  assert.equal(fs.readFileSync(lock, 'utf8'), String(DEAD));
  fs.rmSync(lock);
});

test('an empty lock (owner not written yet) is waited for, not removed', async () => {
  fs.writeFileSync(lock, '');
  age(5000);
  await assert.rejects(withLock(() => {}, { timeout: 300 }), /Another tmr process/);
  assert.ok(fs.existsSync(lock));
  fs.rmSync(lock);
});

test('a lock released while we look at it is simply retried', async () => {
  fs.writeFileSync(lock, '');
  // Another process releases it (withLock's wait blocks this one, so a timer here can't).
  const other = spawn(process.execPath, ['-e', `setTimeout(() => require('fs').rmSync(${JSON.stringify(lock)}, { force: true }), 150)`]);
  let ran = false;
  await withLock(() => (ran = true), { timeout: 2000 });
  assert.ok(ran);
  await new Promise((r) => (other.exitCode != null ? r(null) : other.on('exit', r)));
});

test('we never release a lock another process holds', async () => {
  await withLock(() => {
    fs.writeFileSync(lock, String(DEAD)); // someone else's now (e.g. after a stale takeover)
  });
  assert.equal(fs.readFileSync(lock, 'utf8'), String(DEAD));
  fs.rmSync(lock);
});
