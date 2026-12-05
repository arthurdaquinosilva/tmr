import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseDuration, formatDuration, parseAt, parseDay, parseDue, roundUp, workTime, InputError } from '../src/time.js';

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

test('parseAt: clock times, days, relative, and future rejection', () => {
  const now = new Date(2026, 10, 21, 15, 0).getTime();
  const d = (day, h, m = 0) => new Date(2026, 10, day, h, m).getTime();
  assert.equal(parseAt('10:30', now), d(21, 10, 30));
  assert.equal(parseAt('16:00', now), d(20, 16)); // still ahead today: the most recent one, yesterday
  assert.equal(parseAt('yesterday 18:00', now), d(20, 18));
  assert.equal(parseAt('Today 9:05', now), d(21, 9, 5));
  assert.equal(parseAt('19/11 08:15', now), d(19, 8, 15));
  assert.equal(parseAt('11/19 08:15', now, { fmt: 'mm/dd' }), d(19, 8, 15));
  assert.equal(parseAt('15m', now), now - 15 * M);
  assert.equal(parseAt('2026-11-20 09:00', now), d(20, 9));
  assert.equal(parseAt('09:00', now, { base: d(18, 12) }), d(18, 9)); // on the base's day
  assert.throws(() => parseAt('today 16:00', now), /future/);
  assert.throws(() => parseAt('16:00', now, { base: now }), /future/);
  assert.throws(() => parseAt('25:00', now), /Invalid time/);
  assert.throws(() => parseAt('soon', now), /Invalid time/);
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

test('parseDue: times, days, dates and spans from now', () => {
  const now = new Date(2026, 11, 4, 15, 0).getTime(); // Friday 15:00
  const d = (m, day, h = 0, min = 0) => new Date(2026, m, day, h, min).getTime();
  assert.equal(parseDue('18:00', now), d(11, 4, 18, 0));
  assert.equal(parseDue('10:00', now), d(11, 5, 10, 0)); // already gone today: tomorrow
  assert.equal(parseDue('tomorrow', now), d(11, 5, 23, 59));
  assert.equal(parseDue('tomorrow 9:30', now), d(11, 5, 9, 30));
  assert.equal(parseDue('fri', now), d(11, 4, 23, 59));
  assert.equal(parseDue('fri 10:00', now), d(11, 11, 10, 0));
  assert.equal(parseDue('monday 9:00', now), d(11, 7, 9, 0));
  assert.equal(parseDue('05/12 18:00', now, 'dd/mm'), d(11, 5, 18, 0));
  assert.equal(parseDue('12/05 18:00', now, 'mm/dd'), d(11, 5, 18, 0));
  assert.equal(parseDue('2026-12-05 18:00', now), d(11, 5, 18, 0));
  assert.equal(parseDue('2026-12-05T18:00', now), d(11, 5, 18, 0));
  assert.equal(parseDue('05/01', now), new Date(2027, 0, 5, 23, 59).getTime()); // next year
  assert.equal(parseDue('3h', now), now + 3 * H);
  assert.equal(parseDue('in 2d', now), now + 48 * H);
  assert.equal(parseDue('+90m', now), now + 90 * M);
  for (const bad of ['', 'soon', '25:00', '45', '31/02x']) assert.throws(() => parseDue(bad, now), InputError, bad);
});

test('workTime counts only work hours when set', () => {
  const from = new Date(2026, 11, 4, 15, 0).getTime();
  assert.equal(workTime(from, from + 72 * H, ''), 72 * H);
  assert.equal(workTime(from, from + 72 * H, '09:00-18:00'), 27 * H); // Fri 15-18, Sat, Sun, Mon 9-15
  assert.equal(workTime(from, from + H, '09:00-18:00'), H);
  assert.equal(workTime(from + H, from, '09:00-18:00'), 0);
});
