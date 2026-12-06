import { test } from 'node:test';
import assert from 'node:assert/strict';

import { setLiveRows, table, termWidth } from '../src/ui.js';
import { fitFrame } from '../src/commands/shared.js';

test('termWidth asks the terminal every time, not the size cached at the last SIGWINCH', () => {
  /** @type {any} */
  const out = process.stdout;
  const saved = { isTTY: out.isTTY, columns: out.columns, handle: out._handle, env: process.env.COLUMNS };
  try {
    delete process.env.COLUMNS;
    Object.defineProperty(out, 'isTTY', { value: true, configurable: true });
    Object.defineProperty(out, 'columns', { value: 120, configurable: true, writable: true }); // stale
    let live = 60;
    Object.defineProperty(out, '_handle', {
      value: { getWindowSize: (size) => ((size[0] = live), (size[1] = 40), 0) },
      configurable: true,
    });
    assert.equal(termWidth(), 60);
    live = 45; // the window shrank, and no SIGWINCH arrived
    assert.equal(termWidth(), 45);

    out._handle.getWindowSize = () => 1; // the terminal can't be asked: fall back to the cache
    assert.equal(termWidth(), 120);

    process.env.COLUMNS = '80'; // an explicit COLUMNS wins
    assert.equal(termWidth(), 80);
  } finally {
    Object.defineProperty(out, 'isTTY', { value: saved.isTTY, configurable: true });
    Object.defineProperty(out, 'columns', { value: saved.columns, configurable: true, writable: true });
    Object.defineProperty(out, '_handle', { value: saved.handle, configurable: true, writable: true });
    if (saved.env === undefined) delete process.env.COLUMNS;
    else process.env.COLUMNS = saved.env;
  }
});

test('a live view too short for records shows the summary and totals only', () => {
  const saved = process.env.COLUMNS;
  process.env.COLUMNS = '40';
  try {
    const columns = [
      { header: 'ID', align: /** @type {const} */ ('right') },
      { header: 'Task', flex: true, max: 32 },
      { header: 'Description', drop: 7, max: 40 },
      { header: 'Duration', align: /** @type {const} */ ('right') },
    ];
    const rows = ['t1', 't2', 't3'].map((id, i) => [id, `Task ${i}`, 'a description much too long to fit in a table row', `0${i}h 00m 00s`]);
    const footer = [['3 tasks', 'Total 03h']];
    const full = table({ columns, rows, footer });
    assert.match(full, /Description │ a description/); // records, then
    assert.match(full, /║ ID │ Task +│ +Duration ║/); // the summary
    setLiveRows(12); // a short live window
    const live = table({ columns, rows, footer });
    assert.doesNotMatch(live, /Description │/);
    assert.match(live, /^╔═+╤/); // the summary is the box now
    assert.match(live, /║ t3 │ Task 2 +│ 02h 00m 00s ║/);
    assert.match(live, /║ 3 tasks +Total 03h ║/);
    assert.ok(live.split('\n').length <= 12);
    setLiveRows(100); // tall enough: records stay
    assert.match(table({ columns, rows, footer }), /Description │/);
  } finally {
    setLiveRows(0);
    if (saved === undefined) delete process.env.COLUMNS;
    else process.env.COLUMNS = saved;
  }
});

test('fitFrame cuts wide lines and keeps the bottom of a tall frame', () => {
  const frame = Array.from({ length: 10 }, (_, i) => `line ${i} ${'x'.repeat(30)}`).join('\n');
  const lines = fitFrame(frame, 20, 4);
  assert.equal(lines.length, 4);
  assert.match(lines[0], /^ {2}↑ 7 more lines/); // the note is cut to the width too
  assert.match(lines[3], /^line 9 x+…$/);
  assert.ok(lines.every((l) => [...l].length <= 20));
  assert.deepEqual(fitFrame('a\nb', 0, 0), ['a', 'b']); // unknown size: unchanged
});
