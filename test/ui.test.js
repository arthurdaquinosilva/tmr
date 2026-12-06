import { test } from 'node:test';
import assert from 'node:assert/strict';

import { termWidth } from '../src/ui.js';
import { scrollKey, viewport } from '../src/commands/shared.js';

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

test('viewport: a live view follows the bottom, or stays where you scrolled', () => {
  const text = Array.from({ length: 10 }, (_, i) => `line ${i} ${'x'.repeat(30)}`).join('\n');
  const bottom = viewport(text, { cols: 20, rows: 4 });
  assert.deepEqual([bottom.top, bottom.max, bottom.total], [6, 6, 10]);
  assert.match(bottom.lines[3], /^line 9 x+…$/); // cut to the width, never wrapped
  assert.ok(bottom.lines.every((l) => [...l].length <= 20));
  assert.match(viewport(text, { rows: 4, top: 2 }).lines[0], /^line 2 /);
  assert.equal(viewport(text, { rows: 4, top: 99 }).top, 6); // clamped
  assert.deepEqual(viewport('a\nb', { rows: 5 }), { lines: ['a', 'b'], top: 0, max: 0, total: 2 }); // fits: no scrolling
});

test('scrollKey: keys and the mouse wheel move a live view; reaching the end follows the bottom again', () => {
  const st = { top: 10, max: 20, page: 5 };
  assert.deepEqual(scrollKey('\x1b[A', st), { top: 9 });
  assert.deepEqual(scrollKey('k', st), { top: 9 });
  assert.deepEqual(scrollKey('\x1b[B', st), { top: 11 });
  assert.deepEqual(scrollKey('\x1b[5~', st), { top: 5 });
  assert.deepEqual(scrollKey(' ', st), { top: 15 });
  assert.deepEqual(scrollKey('g', st), { top: 0 });
  assert.deepEqual(scrollKey('G', st), { top: null });
  assert.deepEqual(scrollKey('\x1b[<64;10;5M', st), { top: 7 }); // wheel up
  assert.deepEqual(scrollKey('\x1b[<65;10;5M', st), { top: 13 }); // wheel down
  assert.deepEqual(scrollKey('\x1b[6~', { top: 18, max: 20, page: 5 }), { top: null }); // past the end: follow
  assert.deepEqual(scrollKey('\x1b[A', { top: 0, max: 20, page: 5 }), { top: 0 });
  assert.deepEqual(scrollKey('q', st), { quit: true });
  assert.deepEqual(scrollKey('\x03', st), { quit: true }); // Ctrl+C in raw mode
  assert.equal(scrollKey('x', st), null);
});
