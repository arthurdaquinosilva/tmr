import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseDuration, formatDuration, parseAt, parseDay, roundUp, InputError } from '../src/time.js';

const H = 3_600_000;
const M = 60_000;

test('parseDuration accepts the common forms', () => {
  assert.equal(parseDuration('1h2m3s'), H + 2 * M + 3000);
  assert.equal(parseDuration('1h 30m'), 90 * M);
  assert.equal(parseDuration('1.5h'), 90 * M);
  assert.equal(parseDuration('45'), 45 * M);
  assert.equal(parseDuration('1:30'), 90 * M);
  assert.equal(parseDuration('2d'), 48 * H);
});

test('parseDuration rejects garbage', () => {
  for (const bad of ['', 'abc', '1x', '1h banana', 'h']) {
    assert.throws(() => parseDuration(bad), InputError, bad);
  }
});

test('formatDuration', () => {
  assert.equal(formatDuration(36 * M + 8000), '00h 36m 08s');
  assert.equal(formatDuration(125 * H), '125h 00m 00s');
  assert.equal(formatDuration(H + 2 * M, { compact: true }), '1h 02m');
  assert.equal(formatDuration(8000, { compact: true }), '8s');
});

test('parseAt: clock time, relative, and future rejection', () => {
  const now = new Date(2026, 10, 21, 15, 0).getTime();
  assert.equal(parseAt('10:30', now), new Date(2026, 10, 21, 10, 30).getTime());
  assert.equal(parseAt('15m', now), now - 15 * M);
  assert.equal(parseAt('2026-11-20 09:00', now), new Date(2026, 10, 20, 9, 0).getTime());
  assert.throws(() => parseAt('16:00', now), /future/);
});

test('parseDay', () => {
  const now = new Date(2026, 10, 21, 15, 0).getTime(); // Saturday
  assert.equal(parseDay('today', now), new Date(2026, 10, 21).getTime());
  assert.equal(parseDay('week', now), new Date(2026, 10, 16).getTime()); // Monday
  assert.equal(parseDay('month', now), new Date(2026, 10, 1).getTime());
  assert.equal(parseDay('21/11', now, 'dd/mm'), new Date(2026, 10, 21).getTime());
  assert.equal(parseDay('11/21', now, 'mm/dd'), new Date(2026, 10, 21).getTime());
  assert.equal(parseDay('3d', now), new Date(2026, 10, 18).getTime());
});

test('roundUp', () => {
  assert.equal(roundUp(16 * M, 15 * M), 30 * M);
  assert.equal(roundUp(15 * M, 15 * M), 15 * M);
  assert.equal(roundUp(7, 0), 7);
});
