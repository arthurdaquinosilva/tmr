// Daylight-saving changes, in a time zone that has them. New York in 2026:
// clocks go forward on 8 March (a 23h day) and back on 1 November (a 25h day).
process.env.TZ = 'America/New_York';

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const { addDays, parseDay, parseDue, workTime, startOfDay } = await import('../src/time.js');
const local = (m, d, h = 0, min = 0) => new Date(2026, m - 1, d, h, min).getTime();
const H = 3_600_000;

test('the time zone has DST here (guards the other tests)', () => {
  assert.equal(local(11, 2) - local(11, 1), 25 * H);
  assert.equal(local(3, 9) - local(3, 8), 23 * H);
});

test('addDays lands on midnight across DST changes', () => {
  assert.equal(addDays(local(11, 1, 12), 1), local(11, 2));
  assert.equal(addDays(local(11, 2, 12), -1), local(11, 1));
  assert.equal(addDays(local(3, 8, 12), 1), local(3, 9));
  assert.equal(addDays(local(3, 9, 0, 30), -1), local(3, 8));
  assert.equal(addDays(local(10, 30), 7), local(11, 6));
});

test('yesterday, week and 7d count calendar days, not 24h blocks', () => {
  assert.equal(parseDay('yesterday', local(11, 2, 10)), local(11, 1));
  assert.equal(parseDay('yesterday', local(3, 9, 0, 30)), local(3, 8));
  assert.equal(parseDay('7d', local(11, 4, 10)), local(10, 28));
  assert.equal(parseDay('week', local(11, 4, 10)), local(11, 2)); // Monday
  assert.equal(parseDay('week', local(3, 11, 10)), local(3, 9));
});

test('deadlines across a DST change keep their wall-clock time', () => {
  assert.equal(parseDue('tomorrow 9:00', local(10, 31, 20)), local(11, 1, 9));
  assert.equal(parseDue('tomorrow', local(3, 7, 20)), local(3, 8, 23, 59));
  assert.equal(parseDue('mon 18:00', local(10, 30, 12)), local(11, 2, 18)); // Friday → Monday over the change
  assert.equal(parseDue('8:00', local(3, 7, 22)), local(3, 8, 8)); // already gone today: tomorrow
});

test('workTime counts each day\'s work hours once on 23h and 25h days', () => {
  assert.equal(workTime(local(10, 31), local(11, 3), '09:00-17:00'), 3 * 8 * H);
  assert.equal(workTime(local(3, 7), local(3, 10), '09:00-17:00'), 3 * 8 * H);
  assert.equal(workTime(local(11, 1), local(11, 2), ''), 25 * H);
});

test('startOfDay is local midnight on the 25h day', () => {
  assert.equal(startOfDay(local(11, 1, 23, 30)), local(11, 1));
});

test('--until a DST day includes its last hour', () => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'tmr-dst-'));
  const bin = fileURLToPath(new URL('../bin/tmr.js', import.meta.url));
  const run = (...args) => spawnSync(process.execPath, [bin, ...args], { env: { ...process.env, TZ: 'America/New_York', TMR_HOME: home, NO_COLOR: '1', COLUMNS: '' }, encoding: 'utf8' });
  run('start', 'late', '--at', '2026-11-01 23:15');
  run('pause', '--at', '2026-11-01 23:45');
  const out = run('report', '--since', '2026-11-01', '--until', '2026-11-01').stdout;
  assert.match(out, /late/);
  assert.match(out, /Total 00h 30m 00s/);
});
