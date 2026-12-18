# CLI Reference

This document describes the current `timertab` command-line interface as implemented in the codebase.

## Root Command

`timertab` manages native `systemd` timers from a YAML config file.

Running `timertab` with no arguments prints help.

Global flags:

- `-h`, `--help`: show help
- `-V`, `--version`: print the build version
- `--show-ai-skill`: print the bundled timertab skill to stdout
- `-v`, `--verbose`: increase verbosity; repeat as `-vv` or `-vvv` for more detail
- `--color auto|always|never`: control ANSI color and syntax highlighting; defaults to `auto`

Verbosity:

- Default output is quiet: primary command output, warnings, and errors.
- `-v` prints high-level progress phases such as validation, save, reconcile, and auto-commit.
- `-vv` also prints lower-level reconcile/apply phases such as rendering desired units, scanning existing unit files, and applying systemd manager operations.
- `-vvv` is reserved for future debug-level diagnostics.

Output streams:

- Command results go to stdout: paths, `ok` from `validate`, diff plans, status, JSON, and apply/save reports.
- Warnings, errors, notices such as a missing config, progress lines, and the `render` summary go to stderr.

Color:

- `--color=auto` colorizes terminal output and disables color when stdout is redirected.
- `--color=always` forces ANSI color even when output is captured.
- `--color=never` disables ANSI color.
- `NO_COLOR` disables color when `--color=auto` is used.
- Machine-readable output such as `status --json` is not colorized.

`--show-ai-skill` prints the repository skill from `skills/timertab/SKILL.md` exactly as bundled in the binary. It does not read configuration or contact systemd, so it can be redirected into a file for either a user or an AI agent.

Legacy root shorthands are still accepted:

- `timertab -e` or `timertab --edit` -> `timertab edit`
- `timertab -l`, `timertab --list`, or `timertab --print-config` -> `timertab list`
- `timertab --print-path` -> `timertab print-path`

These legacy shorthands are mutually exclusive and are recognized only before a
subcommand or `--`. Flag values and arguments passed to jobs are preserved.

## Config Path Resolution

Commands that work with the main config file resolve its path in this order:

1. `--config <path>`
2. `${TIMERTAB_CONFIG_DIR}/timertab.yaml`
3. `${XDG_CONFIG_HOME}/timertab/timertab.yaml`
4. `$HOME/.config/timertab/timertab.yaml`

Generated unit files live under the target manager's unit directory:

- for non-root users: `${XDG_CONFIG_HOME}/systemd/user`
- for non-root users when `XDG_CONFIG_HOME` is unset: `$HOME/.config/systemd/user`
- for root: `/etc/systemd/system`

## Command Summary

| Command | Purpose |
| --- | --- |
| `timertab list` | Print the current config file |
| `timertab print-path` | Print the resolved config path |
| `timertab validate` | Validate the active config file and print `ok` on success |
| `timertab edit` | Open the config in an editor, validate it, save it, and usually apply it |
| `timertab apply` | Reconcile systemd units to match the config without opening an editor |
| `timertab diff` | Preview unit file creates/modifies/deletes without writing |
| `timertab status` | Show summary status for configured jobs |
| `timertab status <id>` | Show a detailed report for one job |
| `timertab doctor` | Show active, orphaned, ejected, and other-instance timertab unit files |
| `timertab logs <id>` | Show `journalctl` output for one job |
| `timertab trigger <id>` | Start one job's generated service immediately |
| `timertab add` | Add a configured job without opening an editor |
| `timertab rm` | Remove a configured job and apply pruning |
| `timertab enable <id>` | Mark a job enabled, save config, and apply |
| `timertab disable <id>` | Mark a job disabled, save config, and apply |
| `timertab eject <id>` | Stop managing a job but leave its unit files in place |
| `timertab adopt <id>` | Resume managing previously ejected unit files |
| `timertab import` | Convert crontab entries into timertab jobs |
| `timertab render` | Render a crontab review bundle without touching `systemd` |
| `timertab completion <shell>` | Generate shell completion scripts |

## `timertab list`

Usage:

```bash
timertab list [--config <path>]
```

Aliases:

- `timertab print-config`
- legacy root forms: `timertab -l`, `timertab --list`, `timertab --print-config`

Behavior:

- Prints a header line with the resolved config path.
- Prints the raw YAML file contents as stored on disk.
- Syntax-highlights the YAML when color is enabled.
- If the file does not exist, prints `# no timertab file found`.

## `timertab print-path`

Usage:

```bash
timertab print-path [--config <path>]
```

Behavior:

- Resolves the config path using the standard path rules.
- Prints that path and exits.

## `timertab validate`

Usage:

```bash
timertab validate --config <path>
timertab validate
```

Behavior:

- Uses the normal config path resolution by default; `--config` overrides it.
- Loads the YAML file, validates it against the embedded schema and semantic rules, and normalizes missing job IDs in memory.
- Prints `ok` on success.
- Does not write files, call `systemctl`, or modify the config.

## `timertab edit`

Usage:

```bash
timertab edit [--config <path>] [--no-apply] [--no-commit]
```

Legacy forms:

- `timertab -e`
- `timertab --edit`

Behavior:

- Resolves the config path and opens a temporary editing buffer.
- Uses the existing config file when present.
- Uses the built-in default template when the file does not yet exist.
- Resolves the editor in this order: `VISUAL`, `EDITOR`, `editor`, `vi`.
- When validation fails, offers to edit again or quit and discard. EOF quits without saving.
- Persists auto-generated job IDs back into the YAML when needed.
- Preserves the original YAML formatting/comments when normalization does not require rewriting.

Apply behavior:

- Without `--no-apply`, `edit` checks the `systemd >= 247` baseline first.
- On successful validation it writes the config file, reconciles unit files, reloads the target systemd manager when unit files changed, and enables/starts or disables/stops timers only when runtime state needs reconciliation.
- Pruning disables and stops every stale timer before removing any unit file, so a manager failure leaves the definitions in place for a retry.
- Before changing unit files, apply records a pending reload in a hidden `.timertab-<instance>-u<uid>.reload-pending` file in the unit directory and clears it only after `daemon-reload` succeeds. A later apply finishes that reload even when no unit files remain, for example after removing the last job.
- Only regular unit files are managed. A symlink in the timertab namespace (an alias, a dangling link, or a mask) is never rewritten, disabled, or pruned; if a job's unit name is a symlink, `apply` and `diff` fail with a conflict before changing anything.
- `@reboot`-only timers are enabled but not started during apply, so they do not fire immediately. Use `timertab trigger <id>` for an intentional immediate run.
- An enabled job's timer counts as enabled only when its unit-file state is `enabled`. Runtime-only enablement (`enabled-runtime`, lost at reboot), `linked` and `alias` states get a persistent `systemctl enable`. Disabling removes both persistent and runtime enablement (`systemctl disable` and `systemctl disable --runtime`).
- If validation fails, nothing is written or pruned.
- During successful `edit` runs, `-v` prints progress lines such as validation, save, reconcile, reload, and auto-commit phases to stderr.

Git behavior:

- Successful `edit` runs auto-commit changed config by default, including `--no-apply` saves.
- If the config directory is not already inside a git work tree, `timertab` initializes one first.
- `--no-commit` disables auto-commit for that run only.
- The config can also disable auto-commit persistently with `git.auto_commit: false`.

Flags:

- `--config <path>`: override the resolved config path
- `--no-apply`: save validated YAML but do not touch `systemd`
- `--no-commit`: skip the git auto-commit step for this run

Notes:

- A deprecated hidden `--dry-run` flag still exists in code. `timertab diff` is the preferred preview flow.

## `timertab apply`

Usage:

```bash
timertab apply [--config <path>] [--no-commit]
```

Behavior:

- Loads and validates the config file; fails fast without touching `systemd` when
  the config is invalid (no writes, no prune).
- Persists auto-generated job IDs back into the YAML the same way `edit` does,
  preserving comments and formatting.
- Checks the `systemd >= 247` baseline.
- Runs the same reconcile pipeline as `edit`: writes unit files, reloads the manager
  when unit files changed or a managed service/timer reports `NeedDaemonReload`, prunes stale managed units, and enables/starts or
  disables/stops timers as needed.
- Retries a pending reload even when an earlier failed apply already wrote the desired files.
- Auto-commits the config when ID injection changed the file, unless `--no-commit`
  is set or `git.auto_commit` is disabled.

Use `apply` after restoring the config from git or a backup, after `edit --no-apply`,
or from scripts and provisioning tools. Applying a config with an empty `jobs: []`
list is the sanctioned way to remove every timertab-managed unit (the `crontab -r`
equivalent).

Config loading accepts exactly one YAML document. Additional documents, malformed
trailing YAML, and NUL bytes in executable unit values are rejected before apply.
Config saves use atomic replacement with `0600` permissions, preserving symlinks.
Config locks and git auto-commit follow the symlink target: operations through
different symlinks share the target's lock, and commits record the target's contents
in its repository.
When a YAML anchor edit would invalidate aliases or alter other jobs, the config is
saved in canonical YAML instead of retaining the original formatting.

## `timertab diff`

Usage:

```bash
timertab diff [--config <path>]
```

Behavior:

- Loads the config, normalizes IDs, renders the desired unit set, and compares it with existing managed unit files.
- Prints lines such as `would create ...`, `would modify ...`, and `would delete ...`.
- Ends with a summary line like `summary: create=1 modify=0 delete=2`.
- Does not write files or call `systemctl`.

## `timertab status`

Usage:

```bash
timertab status [id] [--config <path>] [--json]
```

Summary mode:

- `timertab status` prints one row per configured job.
- Columns are `id`, `last_run`, `next_trigger`, and `result`.
- `result` is normalized to `pass`, `fail`, `never ran`, or `unknown`.
- `last_run` is the later of the timer's last trigger and the service's last start, so runs started with `timertab trigger` count. Service start times are known only since the service manager started; `next_trigger` always comes from the timer.
- `never ran` means neither the timer nor the service has a recorded run, even though the service reports the default `success` result.
- `--json` is only supported in summary mode; `status <id> --json` fails even when the config is missing.
- When the config file is missing, a notice goes to stderr; with `--json`, stdout still carries `{"jobs":[]}`.
- Units with `LoadState=not-found` are treated as missing, including when `systemctl show` exits successfully.

Detail mode:

- `timertab status <id>` prints a detailed report for one job.
- Includes overview fields, current unit names/paths/states, the job YAML, rendered service and timer unit bodies, recent log lines, and suggested diagnostic commands.
- The detailed view does not support `--json`.
- When color is enabled, the detailed view highlights statuses, job YAML, rendered unit snippets, and example diagnostic commands.

Behavior notes:

- Non-root mode inspects units with `systemctl --user show`; root mode uses `systemctl show`.
- Missing units are reported as `unknown` or `missing` instead of hard-failing.
- If no config file exists, `status` prints the resolved missing path instead of silently exiting.
- Jobs whose timer has never triggered are reported as `never ran` instead of `pass`.
- The detailed log preview uses `journalctl --user -u <service> -n 20 --no-pager` for non-root users and `journalctl -u <service> -n 20 --no-pager` for root.

## `timertab doctor`

Usage:

```bash
timertab doctor [--config <path>]
```

Behavior:

- Scans the current UID's systemd unit directory for `timertab-*` service and timer files.
- Classifies units as `active-config`, `orphan-managed`, `managed-other-instance`, or `ejected-or-foreign`.
- Lists symlinks in the namespace without following them as `link`, `dangling-link`, or `masked`, with the link target in the path column.
- Does not call `systemctl` or mutate files.

## `timertab logs`

Usage:

```bash
timertab logs <id> [--config <path>] [-n <lines>] [-f] [--since <date>] [--until <date>] [--no-pager]
```

Behavior:

- Resolves the service unit name for the given job ID.
- Runs `journalctl --user -u <service unit>` for non-root users and `journalctl -u <service unit>` for root.
- Streams output directly from `journalctl`.

Flags:

- `--config <path>`: override the config path
- `-n`, `--lines <N>`: show the most recent N lines
- `-f`, `--follow`: follow the journal
- `--since <DATE>`: pass a `--since` filter to `journalctl`
- `--until <DATE>`: pass an `--until` filter to `journalctl`
- `--no-pager`: pass `--no-pager` to `journalctl`

## `timertab trigger`

Usage:

```bash
timertab trigger <id> [--config <path>]
```

Behavior:

- Loads the config, normalizes IDs, and resolves the generated service unit name for the selected job.
- Runs `systemctl --user start <service unit>` for non-root users and `systemctl start <service unit>` for root.
- Does not modify the config file.
- Prints a success line with the job ID and resolved service unit name.

## `timertab add`

Usage:

```bash
timertab add [--config <path>] --when <schedule> [--name <name>] [--id <id>] [--env K=V]... [--no-apply] [--no-commit] -- <command...>
```

Behavior:

- Appends a job to the active config, generating an ID when `--id` is omitted.
- A single command argument is saved as shell shorthand; multiple command arguments are saved as explicit argv.
- Reconciles systemd units unless `--no-apply` is set.

## `timertab rm`

Usage:

```bash
timertab rm <id> [--config <path>] [--no-apply] [--no-commit]
```

Behavior:

- Removes the job from the config file.
- Reconciles systemd units so the removed job's managed units are pruned unless `--no-apply` is set.
- Unlike `eject`, ownership is not handed over; this is the destructive delete path.

## `timertab enable`

Usage:

```bash
timertab enable <id> [--config <path>] [--no-commit]
```

Behavior:

- Loads the config and sets `jobs[].enabled` to `true` for the selected job.
- Saves the config file, preserving user comments and formatting.
- Checks the `systemd >= 247` baseline.
- Applies the resulting reconcile plan.
- Auto-commits the config change (`timertab: enable job <id>`) unless `--no-commit`
  is set or `git.auto_commit` is disabled.

Output includes the saved config path and the same apply report used by `edit`.

## `timertab disable`

Usage:

```bash
timertab disable <id> [--config <path>] [--no-commit]
```

Behavior:

- Loads the config and sets `jobs[].enabled` to `false` for the selected job.
- Saves the config file, preserving user comments and formatting.
- Checks the `systemd >= 247` baseline.
- Applies the resulting reconcile plan.
- Auto-commits the config change (`timertab: disable job <id>`) unless `--no-commit`
  is set or `git.auto_commit` is disabled.

Output includes the saved config path and the same apply report used by `edit`.

## `timertab eject`

Usage:

```bash
timertab eject <id> [--config <path>] [--no-commit]
```

Behavior:

- Resolves the current generated service and timer names for the job.
- Removes timertab ownership markers and generated-file edit warnings from those unit files if they exist.
- Checks both files before changing either; conflicting ownership markers and symlinked unit files are rejected.
- Removes the job from the config file and saves the updated config, preserving
  user comments and formatting.
- Does not delete the unit files.
- Does not call `systemctl`.
- Prints a reminder that ejected units may keep running.
- Auto-commits the config change (`timertab: eject job <id>`) unless `--no-commit`
  is set or `git.auto_commit` is disabled.

Warnings:

- If the expected service or timer file is missing, `eject` warns but still removes the job from the config.

Use `eject` when you want the units to remain as normal standalone `systemd` units that `timertab` no longer manages.

## `timertab adopt`

Usage:

```bash
timertab adopt <id> [--config <path>] [--no-apply]
```

Behavior:

- Restores timertab ownership markers to the rendered service and timer filenames for the configured job.
- Checks both files before changing either. Fails if either is missing, is a symlink, or has conflicting UID, instance, or job ownership markers.
- Applies afterward by default so timertab can reconcile the adopted units; use `--no-apply` to only restore markers.

## `timertab import`

Usage:

```bash
timertab import [--stdin] [--stdout] [--config <path>] [--no-apply] [--no-commit]
```

Input behavior:

- If `--stdin` is set, reads crontab input from stdin.
- If stdin is piped, reads from stdin automatically.
- Otherwise runs `crontab -l`.

Output modes:

- If `--stdout` is set, writes imported YAML to stdout.
- If stdout is not a TTY, also writes YAML to stdout automatically.
- Otherwise opens an editor with the imported jobs, then merges the edited result into the main config.

Import behavior:

- Converts supported cron entries into timertab jobs.
- Uses a comment line directly above an entry as its `name`; comments longer than 120 characters are truncated with a warning.
- Carries over supported environment variables into `env`.
- Ignores unsupported global variables such as `MAILTO` and `SHELL` with warnings.
- Strips cron `%` stdin syntax and inline shell comments with warnings. A `#` starts a comment only after unquoted, unescaped whitespace, as in `sh`.
- Skips unsupported or invalid entries with warnings instead of aborting the whole import.
- Generates a v1 config with normalized job IDs. Crontab lines rarely carry a comment to use as a name, so IDs are usually derived from the command itself (`docker builder prune` becomes `docker-builder-prune`); see [ID generation](spec-v1.md#41-id).

Merge behavior:

- Interactive import merges imported jobs into the destination config.
- Duplicate detection is based on execution semantics, not on human-facing fields.
- Duplicates are detected from `run`, `cwd`, `tz`, normalized schedules, and `env`.
- Duplicate `name` or `id` values alone do not make entries distinct.

Apply behavior:

- In interactive mode, `--no-apply` saves the merged config without reconciling `systemd`.
- Without `--no-apply`, the `systemd` baseline is checked before the merged config is saved, so a failed check leaves the config untouched and the import can be retried.
- Successful saves auto-commit the config change (`timertab: import N job(s)`),
  including `--no-apply` saves, unless `--no-commit` is set or `git.auto_commit` is disabled.
- Invalid editor output offers to edit again or quit and discard. EOF quits without saving.
- In stdout mode, import does not touch the config file or `systemd`.

Notes:

- A deprecated hidden `--dry-run` flag still exists in code for merge previews.

## `timertab render`

Usage:

```bash
timertab render [--stdin] [-o <dir>] [--uid <uid>]
```

Behavior:

- Reads crontab input using the same stdin-or-`crontab -l` rules as `import`.
- Converts the input to timertab jobs.
- Renders service and timer units for each imported job.
- Writes a review bundle to the output directory.

Files written:

- `timertab.yaml`
- one `.service` file per imported job
- one `.timer` file per imported job
- `REPORT.md`
- `.timertab-bundle`, the list of files written by this render

Refresh and permissions:

- Every file is written with mode `0600`, owned by the invoking user, because the bundle contains
  imported commands and environment values. When `render` runs as root (for example in a rootful
  Docker container) into a directory owned by another user, the files are owned by that user.
  A newly created output directory gets mode `0700`; an existing directory keeps its permissions.
- Share a reviewed bundle explicitly, for example with `chmod -R go+rX <dir>`.
- Rendering again into the same directory replaces the bundle: unit files listed in the previous
  `.timertab-bundle` but not part of the new bundle are removed. Other files are never touched.
- All destinations are checked and all content is staged before anything is replaced. If a
  destination is a symlink, a directory, or a unit file timertab did not render, `render` fails
  and leaves the previous bundle unchanged.
- Files are replaced inside the output directory, so it works when the directory is a bind mount.

Flags:

- `--stdin`: read crontab input from stdin
- `-o`, `--output <dir>`: output directory, default `output`
- `--uid <uid>`: UID embedded into generated unit names, default `1000`

Important properties:

- `render` never touches live systemd unit directories.
- `render` never calls `systemctl`.
- `render` works even when `systemd` is not installed.
- `REPORT.md` includes imported jobs, warnings, and cron-vs-systemd caveats.

## `timertab completion`

Usage:

```bash
timertab completion <shell>
```

Available shells:

- `bash`
- `zsh`
- `fish`
- `powershell`

Behavior:

- Prints a completion script to stdout.
- Intended to be redirected into the appropriate completion directory for the shell.

## Operational Notes

Commands that modify managed units:

- `edit` without `--no-apply`
- `trigger`
- `enable`
- `disable`
- interactive `import` without `--no-apply`

Commands that inspect but do not modify `systemd`:

- `status`
- `logs`

Commands that do not touch `systemd` at all:

- `list`
- `print-path`
- `validate`
- `diff`
- `eject`
- `import --stdout`
- `render`
- `completion`
