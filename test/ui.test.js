import { test } from 'node:test';
import assert from 'node:assert/strict';

import { termWidth } from '../src/ui.js';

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
