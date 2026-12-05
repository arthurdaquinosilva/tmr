import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

import * as T from '../tasks.js';
import { DEFAULT_CONFIG, dbPath } from '../store.js';
import { InputError, parseDuration, parseWorkHours } from '../time.js';
import { c, ok, pad, statusBadge, warn } from '../ui.js';
import { addTask, dur, findTask } from './shared.js';

// ───────────────────────── setup ─────────────────────────

const CONFIG_HELP = {
  exclusive: 'true|false  Starting a task pauses every other running task',
  dateFormat: 'dd/mm|mm/dd|iso  How dates are shown and parsed',
  rate: 'number  Default hourly rate for reports (0 = off)',
  currency: 'text  Currency symbol for amounts',
  round: 'duration  Round each task up in reports, e.g. 15m (empty = off)',
  warnAfter: 'duration  Flag a timer that has run this long without a pause (forgotten?), e.g. 12h (empty = off)',
  threshold: 'duration  Hours each task should get: Missing column, deadline forecasts, ⚑ once reached, e.g. 8h (empty = off)',
  workHours: 'HH:MM-HH:MM  Deadline forecasts only count these hours of each day, e.g. 09:00-18:00 (empty = all day)',
  parallel: 'auto|number  Tasks you work on at once, for deadline forecasts; auto = the timers running now (1 = one after another)',
  color: 'auto|always|never  Colored output',
};

function coerceConfig(key, value) {
  switch (key) {
    case 'exclusive':
      if (!/^(true|false|yes|no|on|off|1|0)$/i.test(value)) throw new InputError('exclusive must be true or false');
      return /^(true|yes|on|1)$/i.test(value);
    case 'dateFormat':
      if (!['dd/mm', 'mm/dd', 'iso'].includes(value)) throw new InputError('dateFormat must be dd/mm, mm/dd or iso');
      return value;
    case 'rate': {
      const n = Number(value);
      if (Number.isNaN(n) || n < 0) throw new InputError('rate must be a positive number');
      return n;
    }
    case 'round':
      if (value) parseDuration(value);
      return value;
    case 'warnAfter':
    case 'threshold':
      // "0" or "" turns it off
      return value && parseDuration(value) > 0 ? value : '';
    case 'workHours': {
      if (!value) return '';
      const { start, end } = parseWorkHours(value);
      const hm = (min) => `${String(Math.floor(min / 60)).padStart(2, '0')}:${String(min % 60).padStart(2, '0')}`;
      return `${hm(start)}-${hm(end)}`;
    }
    case 'parallel': {
      const v = String(value).trim().toLowerCase();
      if (v === 'auto') return 'auto';
      if (!/^\d+$/.test(v) || Number(v) < 1 || Number(v) > 99) throw new InputError('parallel must be auto or a whole number from 1 to 99');
      return String(Number(v));
    }
    case 'color':
      if (!['auto', 'always', 'never'].includes(value)) throw new InputError('color must be auto, always or never');
      return value;
    default:
      return value;
  }
}

export function config(ctx) {
  const { db, positionals, values } = ctx;
  const [key, value] = positionals;
  if (key && !(key in DEFAULT_CONFIG)) {
    throw new InputError(`Unknown setting "${key}". Available: ${Object.keys(DEFAULT_CONFIG).join(', ')}`);
  }
  if (values.json) {
    if (key) throw new InputError('--json shows every setting; leave out the key');
    return void process.stdout.write(JSON.stringify({ ...db.config, dataFile: dbPath() }, null, 2) + '\n');
  }
  if (!key) {
    const kw = Math.max(...Object.keys(DEFAULT_CONFIG).map((k) => k.length));
    for (const [k, help] of Object.entries(CONFIG_HELP)) {
      const v = db.config[k];
      const shown = v === '' ? c.dim('(off)') : String(v);
      const changed = v !== DEFAULT_CONFIG[k] ? c.cyan(' *') : '';
      ok(`  ${pad(c.bold(k), kw)}  ${pad(shown + changed, 10)}  ${c.dim(help)}`);
    }
    ok(c.dim(`\n  Data file: ${dbPath()}`));
    return;
  }
  if (values.unset) {
    db.config[key] = DEFAULT_CONFIG[key];
    ok(`${c.green('✔')} ${key} reset to ${JSON.stringify(DEFAULT_CONFIG[key])}`);
    ctx.dirty = true;
    return;
  }
  if (value === undefined) {
    ok(String(db.config[key]));
    return;
  }
  db.config[key] = coerceConfig(key, value);
  ok(`${c.green('✔')} ${key} = ${JSON.stringify(db.config[key])}`);
  ctx.dirty = true;
}

/** Import from the `time-tracker-cli` package (the `timer` command). */
export function importOld(ctx) {
  const { db, positionals, values, now } = ctx;
  const file = positionals[0] ?? path.join(os.homedir(), '.config', 'configstore', 'time-tracker-cli.json');
  let data;
  try {
    data = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (err) {
    throw new InputError(`Could not read ${file}: ${err.code === 'ENOENT' ? 'file not found' : err.message}`);
  }
  const old = data.tasks ?? {};
  let imported = 0;
  let skipped = 0;
  for (const [key, ot] of Object.entries(old)) {
    if (findTask(db, key) && !values.force) {
      skipped++;
      warn(`Skipped "${key}" (already exists, use --force to overwrite)`);
      continue;
    }
    const timings = ot.timings ?? (ot.start ? [{ start: ot.start, stop: ot.stop }] : []);
    const sessions = timings
      .filter((t) => t.start)
      .map((t) => ({ start: new Date(t.start).toISOString(), ...(t.stop ? { end: new Date(t.stop).toISOString() } : {}) }));
    // only the last session may be open
    sessions.forEach((s, i) => {
      if (!s.end && i < sessions.length - 1) s.end = sessions[i + 1].start;
    });
    const createdAt = sessions[0]?.start ?? new Date(now).toISOString();
    const last = sessions.at(-1);
    const task = {
      key,
      description: ot.description ?? '',
      createdAt,
      finishedAt: ot.status === 'FINISHED' && last?.end ? last.end : null,
      sessions,
      adjustments: [],
    };
    if (!values['dry-run']) addTask(db, task);
    imported++;
    ok(`  ${statusBadge(T.statusOf(task))}  ${pad(key, 24)} ${dur(T.totalMs(task, now))}`);
  }
  ok(
    `${c.green('✔')} ${values['dry-run'] ? 'Would import' : 'Imported'} ${imported} task${imported === 1 ? '' : 's'}` +
      (skipped ? c.dim(` · ${skipped} skipped`) : '') +
      c.dim(` from ${file}`),
  );
  if (!values['dry-run'] && imported) ctx.dirty = true;
}

export function completion(ctx, _commands) {
  const shell = ctx.positionals[0] ?? path.basename(process.env.SHELL ?? 'zsh');
  if (shell === 'zsh') {
    process.stdout.write(`#compdef tmr
# Add to ~/.zshrc (after compinit):  source <(tmr completion zsh)
_tmr() {
  if (( CURRENT == 2 )); then
    local -a cmds
    cmds=(\${(f)"$(tmr _complete commands 2>/dev/null)"})
    _describe 'command' cmds
  else
    local -a keys
    keys=(\${(f)"$(tmr _complete tasks 2>/dev/null)"})
    compadd -- "\${keys[@]}"
  fi
}
compdef _tmr tmr
`);
  } else if (shell === 'bash') {
    process.stdout.write(`# Add to ~/.bashrc:  source <(tmr completion bash)
_tmr() {
  local cur=\${COMP_WORDS[COMP_CWORD]} IFS=$'\\n' k
  cur=\${cur//\\\\/}
  COMPREPLY=()
  if [ "$COMP_CWORD" -eq 1 ]; then
    COMPREPLY=($(compgen -W "$(tmr _complete names 2>/dev/null)" -- "$cur"))
  else
    while IFS= read -r k; do
      [[ $k == "$cur"* ]] && COMPREPLY+=("$(printf '%q' "$k")")
    done < <(tmr _complete tasks 2>/dev/null)
  fi
}
complete -F _tmr tmr
`);
  } else {
    throw new InputError(`Unsupported shell "${shell}". Use zsh or bash`);
  }
}

export function complete(ctx, commands) {
  const what = ctx.positionals[0];
  if (what === 'tasks') {
    const tasks = Object.values(ctx.db.tasks).sort((a, b) => T.lastActivity(b, ctx.now) - T.lastActivity(a, ctx.now));
    process.stdout.write(tasks.map((t) => t.key).join('\n') + '\n');
  } else if (what === 'commands') {
    process.stdout.write(commands.filter((cm) => !cm.hidden).map((cm) => `${cm.name}:${cm.summary.replace(/:/g, '\\:')}`).join('\n') + '\n');
  } else if (what === 'names') {
    process.stdout.write(commands.filter((cm) => !cm.hidden).flatMap((cm) => [cm.name, ...cm.aliases]).join('\n') + '\n');
  }
}
