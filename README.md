# timertab

**tl;dr**: It's basically better `crontab -e`/`crontab -l`, using systemd timers under the hood.

Basic commands:

* `timertab -e` - opens YAML file that defines your jobs and timings
* `timertab -l` - prints your YAML
* `timertab status` - prints summary.
* `timertab status <job-id>` - print info & diagnostic tips


## Convert existing crontab to systemd timers


No install needed. Pipe your crontab in, get rendered systemd units out:

```bash
crontab -l |
  docker run --network none --rm -i -v "$PWD/output:/output" ghcr.io/ginden/timertab-import
```

Open `output` folder, inspect YAML & systemd timers and services.

## Cool features

## No lock-in

`timertab` generates systemd timers that will work until end of time. CLI is needed only for easy edits.

You can use `timertab` to create timer and then just remove it from `timertab` management using `timertab eject <job-id>`

### 🪝 Success and failure hooks

Run a command when a job succeeds or fails.

```yaml
on_success:
  command: "echo ok"
on_failure:
  command: 'notify-send "Backup failed"'
```

Hooks receive proper context in enviroment variables: `TIMERTAB_JOB_ID`, `TIMERTAB_UNIT`, `SERVICE_RESULT`, `EXIT_CODE`, `EXIT_STATUS`.

### 🔀 Multiple schedules per job

One job can fire at different times:

```yaml
when:
  - "0 9 * * *"
  - "0 18 * * *"
```

### Git auto-commit

Every successful config change (`edit`, `add`, `rm`, `enable`, `disable`, `eject`, `import`, and ID normalization during `apply`) is automatically committed to a local git repo, including saves with `--no-apply`. Disable with `--no-commit` or in config.

## Quick start

### Install

```bash
go install github.com/ginden/timertab/cmd/timertab@latest
```

Or from a local clone:

```bash
make install
```

Tagged GitHub releases publish standalone static Linux binaries, `tar.gz`,
`.pkg.tar.zst`, `.deb`, and `.rpm` assets for both `amd64` and `arm64`.

If you want a native package instead of `go install`, download one from [the latest release](https://github.com/Ginden/timertab/releases/latest):

```bash
# Debian/Ubuntu
sudo dpkg -i timertab_*_amd64.deb
# or
sudo dpkg -i timertab_*_arm64.deb

# Fedora/RHEL/openSUSE
sudo rpm -i timertab-*.x86_64.rpm
# or
sudo rpm -i timertab-*.aarch64.rpm

# Arch Linux and derivatives
sudo pacman -U timertab-*.pkg.tar.zst
```

### Editing

```bash
timertab -e
```

This will open your `$EDITOR` with the config file. Add a job:

```yaml
$schema: "https://raw.githubusercontent.com/ginden/timertab/v1.4.0/schema/v1.json"
version: 1
instance_id: work
jobs:
  - name: clean temp files
    when: "@daily"
    run: "find /tmp -user $USER -mtime +7 -delete"
```

Save and close: it just works.

### Big example

```yaml
$schema: "https://raw.githubusercontent.com/ginden/timertab/v1.4.0/schema/v1.json"
version: 1
jobs:
  - name: backup documents
    when:
      - "0 9 * * *"
      - "0 18 * * *"
    tz: "America/New_York"
    run:
      - /usr/bin/rsync
      - -a
      - /home/user/Documents/
      - /mnt/backup/
    cwd: "/home/user"
    systemd:
      service:
        Restart: "on-failure"
        RestartSec: "30s"
      timer:
        AccuracySec: "1m"
    on_failure:
      command: 'notify-send "Backup failed"'
```

In generated timertab-owned directives, literal `%` characters in commands, environment values, and `cwd` are escaped for systemd so values such as `date +%F` run as written.

Raw `systemd:` directive values are not escaped.

Dollar signs in generated command directives are escaped for systemd: shell variables expand in the shell, and list-form arguments retain literal dollars. 

`@weekly` runs at midnight on Sunday, matching `cron` behavior. Stepped day fields such as `*/2` retain their restrictions when the other day field is `*`.

## Usage

| Command | What it does |
|---|---|
| `timertab edit` (or `timertab -e`) | Edit config, validate, and apply (generate and start timers) |
| `timertab edit --no-apply` (or `timertab -e --no-apply`) | Edit and validate only, don't touch systemd |
| `timertab edit --no-commit` | Apply without creating/updating the git history entry for that edit run |
| `timertab apply` | Reconcile systemd units to match the config without opening an editor |
| `timertab list` / `timertab print-config` (or `timertab -l`) | Print current config |
| `timertab status` / `timertab status --json` | Show last run, next trigger, and result for each job |
| `timertab status <id>` | Show detailed runtime state, generated unit definitions, file locations, and diagnostic commands |
| `timertab trigger <id>` | Run one job immediately by starting its generated service unit |
| `timertab add --when <schedule> -- <command>` | Add a job without opening an editor |
| `timertab rm <id>` | Remove a job, then apply pruning of its managed units |
| `timertab eject <id>` | Stop managing a job — its units stay and keep running |
| `timertab adopt <id>` | Resume managing previously ejected unit files |
| `timertab enable <id>` / `timertab disable <id>` | Toggle one job on/off without removing it |
| `timertab logs <id>` | Tail/query journald logs for one job |
| `timertab doctor` | Show active, orphaned, ejected, and other-instance timertab unit files |
| `timertab diff` | Preview create/modify/delete reconcile operations |
| `timertab import` | Convert crontab entries into timertab YAML |
| `timertab render` | Convert crontab input into a review bundle with `timertab.yaml`, rendered units, and `REPORT.md` |
| `timertab validate` / `timertab validate --config <path>` | Validate a config file without applying |
| `timertab print-path` (or `timertab --print-path`) | Show where the config file lives |
| `timertab --show-ai-skill` | Print the bundled timertab skill for users and AI agents |

Config file location:
- `--config <path>` if provided
- `${TIMERTAB_CONFIG_DIR}/timertab.yaml` if `TIMERTAB_CONFIG_DIR` is set
- otherwise `${XDG_CONFIG_HOME:-$HOME/.config}/timertab/timertab.yaml`

The reusable timertab skill is checked into the repository at
[`skills/timertab/SKILL.md`](skills/timertab/SKILL.md). Print the same skill from
an installed binary with `timertab --show-ai-skill`.

### Import or Review an Existing Crontab

To convert your current crontab into `timertab` YAML without applying anything:

```bash
timertab import --stdout > timertab.yaml
```

To generate a review bundle with rendered `systemd` units:

```bash
crontab -l |
  timertab render --stdin --output output
```

`render` writes:

- `output/timertab.yaml`
- one `.service` and one `.timer` file per imported job
- `output/REPORT.md` with imported jobs, warnings, and cron-vs-systemd caveats


If you want the same review flow without installing `timertab` locally, use the published container image:

```bash
crontab -l |
  docker run --network none --rm -i -v "$PWD/output:/output" ghcr.io/ginden/timertab-import
```

### Shell Completions

```bash
# bash
timertab completion bash > ~/.local/share/bash-completion/completions/timertab

#zsh
timertab completion zsh > ~/.zfunc/_timertab

# fish
timertab completion fish > ~/.config/fish/completions/timertab.fish
```

## Requirements

- Linux with **systemd ≥ 247**
- For non-root use: a running user session (`systemctl --user` must work)
- For root use: access to the system manager (`systemctl` without `--user`)

If you need timers to fire while you're logged out:

```bash
loginctl enable-linger "$USER"
```

`timertab` will automatically detect this and print instructions if it's not set up.

## Spec and schema

- [JSON Schema](schema/v1.json) — for editor integration and validation
- [CLI Reference](docs/cli-reference.md) — command-by-command behavior and flags
- [Technical Details](docs/technical-details.md) — implementation, release, and maintenance notes
- [Caveats and Design Choices](docs/caveats.md) — weird edges and opinionated behavior
- [Libraries](docs/libraries.md) — third-party dependencies

## License

[MIT](LICENSE) © Michał Wadas
