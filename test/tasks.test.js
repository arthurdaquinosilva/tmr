import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as T from '../src/tasks.js';

const M = 60_000;
const t0 = new Date(2026, 10, 21, 9, 0).getTime();

test('status follows the lifecycle', () => {
  const task = T.createTask('api', t0);
  assert.equal(T.statusOf(task), T.IDLE);
  T.start(task, t0, t0);
  assert.equal(T.statusOf(task), T.RUNNING);
  T.pause(task, t0 + 10 * M, t0 + 10 * M);
  assert.equal(T.statusOf(task), T.PAUSED);
  T.start(task, t0 + 20 * M, t0 + 20 * M);
  T.finish(task, t0 + 25 * M, t0 + 25 * M);
  assert.equal(T.statusOf(task), T.FINISHED);
  assert.equal(T.totalMs(task, t0 + 60 * M), 15 * M);
  T.start(task, t0 + 30 * M, t0 + 30 * M); // reopen
  assert.equal(T.statusOf(task), T.RUNNING);
  assert.equal(T.totalMs(task, t0 + 40 * M), 25 * M);
});

test('invalid transitions throw', () => {
  const task = T.createTask('api', t0);
  assert.throws(() => T.pause(task, t0, t0), /not running/);
  T.start(task, t0, t0);
  assert.throws(() => T.start(task, t0, t0), /already running/);
  assert.throws(() => T.pause(task, t0 - M, t0), /before the session started/);
  T.pause(task, t0 + 5 * M, t0 + 5 * M);
  assert.throws(() => T.start(task, t0 + M, t0 + 10 * M), /previous session ended/);
  T.finish(task, t0 + 10 * M, t0 + 10 * M);
  assert.throws(() => T.finish(task, t0 + 10 * M, t0 + 10 * M), /already finished/);
});

test('adjustments add and subtract, never below zero', () => {
  const task = T.createTask('api', t0);
  T.adjust(task, 30 * M, 'meeting', t0);
  assert.equal(T.totalMs(task, t0), 30 * M);
  assert.equal(T.statusOf(task), T.IDLE);
  T.adjust(task, -10 * M, '', t0);
  assert.equal(T.totalMs(task, t0), 20 * M);
  assert.throws(() => T.adjust(task, -21 * M, '', t0), /only has/);
});

test('cancel drops the running session', () => {
  const task = T.createTask('api', t0);
  T.start(task, t0, t0);
  T.pause(task, t0 + 5 * M, t0 + 5 * M);
  T.start(task, t0 + 6 * M, t0 + 6 * M);
  T.cancel(task);
  assert.equal(T.statusOf(task), T.PAUSED);
  assert.equal(T.totalMs(task, t0 + 60 * M), 5 * M);
});

test('ranges clip sessions', () => {
  const task = T.createTask('api', t0);
  T.start(task, t0, t0);
  T.pause(task, t0 + 60 * M, t0 + 60 * M);
  const range = { from: t0 + 30 * M, to: null };
  assert.equal(T.totalMs(task, t0 + 90 * M, range), 30 * M);
  assert.equal(T.activeIn(task, t0 + 90 * M, { from: t0 + 61 * M }), false);
});
