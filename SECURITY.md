# Security policy

## Supported versions

Only the latest release gets security fixes.

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private vulnerability reporting instead: on the repository, open
**Security → Report a vulnerability**. You should hear back within a week. Include the version (`tmr --version`),
your OS and the steps to reproduce.

## What is in scope

tmr runs on your computer and reads and writes its own data folder (`~/.config/tmr`, or `TMR_HOME`).

- **The network.** tmr never uses it. A way to make it do so is in scope.
- **Your data is private.** The data file, its copies and crash reports are created readable only by you. A way to
  make them otherwise is in scope.
- **Your data is kept.** Writes are locked and replace the file in one step. A way to lose or corrupt it, including
  with a file crafted for `tmr import` or a damaged `db.json`, is in scope.
- **Text in the app.** Names, descriptions and notes lose control characters before `tmr ui` draws them. A way to
  move the cursor or set the terminal's title through them there is in scope.

`tmr export -f csv` writes text as it is, so a spreadsheet may read a description that starts with `=` as a formula.
