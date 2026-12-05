# Data fixtures

`db-vX.Y.Z.json` is a real `db.json` written by tmr X.Y.Z, running the same
scenario on each version:

```sh
tmr start "Database Task" "index tuning" --at 40m
tmr pause --at 10m
tmr add "Git Task" 1h30m "meeting"
tmr start "Redis Task" && tmr finish "Redis Task"
tmr sub "Database Task" 5m "break"
tmr start "Running Task" --at 2m
tmr config threshold 8h   # 1.6.0 and later
```

`test/cli.test.js` checks that the current version reads each one, keeps every
second, and that `tmr undo` after the first write gives the file back unchanged.
Never edit these files. When the data format changes, add a fixture made by the
last release before the change.
