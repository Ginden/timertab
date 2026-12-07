# Changelog

All notable changes to this project will be documented in this file.

## [1.4.1] - 2026-12-07

### Bug Fixes

- Fix readable syntax colors on dark terminals
- Correct scheduling, config persistence, and unit ownership
- Recover pending reloads and follow config symlink targets

### Documentation

- Simplify README and update examples
- Update examples and restructure install

### Features

- Deterministic job IDs via slug and digest Implemented comprehensive ID generation covering slug creation from job name or command, digest fallback for generic/ambiguous cases, and disambiguation logic. Added new idgen implementation and extensive tests, updated documentation and schema description, and refined NormalizeIDs to reserve explicit IDs and handle ambiguous preferred IDs.

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.4.0

## [1.4.0] - 2026-08-14

### Documentation

- Expand timertab skill with recipes and FAQ
- Align timertab skill with common workflows

### Features

- Add warning comments to generated unit files
- Add bundled timertab AI skill

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.3.2
- Drop PPA build infrastructure Removed build-ppa-source script, GitHub Actions workflow, Debian packaging files, and updated documentation to reflect removal of Launchpad PPA support.

## [1.3.2] - 2026-07-22

### Features

- Add static Linux binary distribution

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.3.0

## [1.3.0] - 2026-07-09

### Bug Fixes

- Preserve config comments in enable/disable/eject/import
- Preserve edit abort prompt input

### Documentation

- Consolidate agent notes into AGENTS.md

### Features

- Escape % characters in unit rendering Add proper escaping of % to %% in systemdQuoted and systemdPath, update documentation to explain raw directive handling and escaping, and extend tests and golden files for percent specifiers.
- @reboot timers enabled but not started Separate enable and start steps for @reboot‑only timers; add skip‑start logic and docs.
- Auto-commit config changes from enable/disable/eject/import
- Add apply command for non-interactive reconcile

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.2.0

### Other

- 2026-07-03 23:50:49+02:00 WIP: main
- Validate raw systemd overrides
- Fix CLI validation and status papercuts
- Match cron star-step day semantics
- Add per-job timezone support
- Add noninteractive job add and rm
- Add systemd-analyze render verification test
- Add adopt command for ejected units
- Add config locking and private file mode
- Add doctor command for timertab unit visibility
- Refresh agent and v1 spec docs

## [1.2.0] - 2026-05-08

### Features

- Add verbosity, color, highlighting

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.1.5

## [1.1.5] - 2026-05-03

### Bug Fixes

- Redirect dpkg-buildpackage output to stderr

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.1.4

## [1.1.4] - 2026-05-03

### Features

- Add Launchpad PPA build workflow and Debian packaging Introduce scripts for source package creation, GitHub Actions workflow to build and upload PPA packages, update documentation to mention PPA installation, add complete Debian packaging files (control, rules, changelog, etc.), and add a test helper for temporary working directory handling.
- Escape WorkingDirectory paths without quotes

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.1.3
- Downgrade go version to 1.22

### Refactor

- Simplify output writes & env export

## [1.1.3] - 2026-04-07

### Features

- Conditionally reload daemon and reconcile timers - Add timer runtime state discovery to avoid unnecessary enable/disable cycles. - Reload daemon only when unit files change. - Update documentation and tests accordingly. - Simplify flow: remove daemon-reload before enabling timers.
- Add trigger command to run job immediately Introduce `timertab trigger` subcommand, update documentation, extend the systemctl executor with a StartService method, and add comprehensive tests for the new functionality.
- Add deb and rpm package support

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.1.2
- Make builds reproducible Add -trimpath flag, commit-based timestamps, module proxy config, and update documentation to note reproducibility features.

## [1.1.2] - 2026-03-23

### Bug Fixes

- Treat legacy default‑instance units as managed Added logic to consider units without an instance marker as managed when the instance is the default. Included tests for this behavior in both the systemd renderer and the CLI discovery code.

### Documentation

- Add detailed descriptions to v1 JSON schema Enhanced schema with comprehensive description fields for top‑level metadata, properties, and definitions, improving editor integration and documentation.
- Add release flow documentation Explain the tag‑driven release process, GitHub Actions automation, and example commands for creating and pushing a version tag.

### Features

- Better logs

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.1.1

## [1.1.1] - 2026-03-19

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.1.0

### Other

- AI description: Update schema references to v1.1.0.
- AI description: Add root‑aware systemd scope handling, refactor unit‑directory resolution, update docs, tests, and CLI commands to use the new scope logic.

## [1.1.0] - 2026-03-17

### Bug Fixes

- Missing render

### Documentation

- Rewrite README a bit

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.0.4

### Other

- AI description: Introduce RunCommand abstraction with shell‑shorthand and explicit argv support, updating config, rendering, docs, schema, and related tests.
- AI description: Add LogPeek field to statusDetail, display recent logs in status output, and implement journalctl fallback handling.
- AI description: WIP: broaden CLI commands, add instance_id handling and config path hierarchy, align README and schema, implement unit reconciliation and import/render workflows, and tighten naming and safety rules.
- AI description: Add CLI reference documentation and update the README with a link to it.
- AI description: Update docs/cli-reference.md and related CLI notes when adding, removing, renaming, or changing command flags or behavior.

## [1.0.4] - 2026-03-07

### Bug Fixes

- Use supported goreleaser changelog mode

## [1.0.3] - 2026-03-07

### Bug Fixes

- Keep release checkout clean

## [1.0.2] - 2026-03-07

### Bug Fixes

- Github CI

### Miscellaneous Tasks

- Update CHANGELOG.md for v1.0.0

## [1.0.0] - 2026-03-07

### Bug Fixes

- Validation
- CI
- .gitignore
- Lol
- Duplcates in import from crontab
- Embed runtime schema validation
- Preserve import commands after cron whitespace
- Reload systemd after reconcile changes
- Align colored status columns

### Documentation

- Refresh README and add install target
- Remove low-level apply output details from README
- Describe edit auto-commit behavior
- Add high-level code comments
- Add authorship disclosure

### Features

- Add timertab status command
- Add job-specific logs command
- Add dry-run preview and diff command
- Support @reboot schedules
- Add crontab import command
- Add persistent timer support
- Add jitter support for randomized delay
- Add per-job service resource limits
- Add git auto-commit for edit/apply
- Add shell completion wiring and docs
- Add enable and disable commands
- Add json output mode for status
- Add raw systemd unit/timer directive overrides
- [**breaking**] Rename systemd.unit overrides to systemd.service
- Make edit/list commands first-class with legacy shorthands
- Hooks
- Add detailed status view
- Improve status presentation
- Support multiple timertab instances

### Miscellaneous Tasks

- Use multiline shell example for default job run
- Deprecate dry-run flags

### Other

- Initial commit
- Implement v1  (thx Codex)
- Work in progress
- OK, maybe it works
- Print created/modified/deleted unit operations
- Report systemctl actions and lingering warning
- Add add/+1 and eject commands
- Make add/+1 editor-driven single-job flow
- Prefix warnings/errors and improve +1 template
- Add --print-config alias for list output
- Some changes, I guess?
- Import improvements
- Speed it up
- Use Go build info as metadata fallback
- Preserve YAML comments when saving config
- Some docs changes
- Render
- Remove cross-user mode and add command


