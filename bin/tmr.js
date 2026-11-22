#!/usr/bin/env node
// Check the Node version before loading anything that needs newer APIs.
const [major] = process.versions.node.split('.').map(Number);
if (major < 22) {
  console.error(`tmr needs Node.js 22 or newer (you have ${process.versions.node}).`);
  process.exit(1);
}

// `tmr export | head` closes the pipe early; that's not an error.
for (const stream of [process.stdout, process.stderr]) {
  stream.on('error', (err) => {
    if (err.code === 'EPIPE') process.exit(0);
    throw err;
  });
}

const { main } = await import('../src/cli.js');
await main(process.argv.slice(2));
