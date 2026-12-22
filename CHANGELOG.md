# Changelog

## 1.5.0 — 2026-12-21

### Added

- **Auto Remote Attach:** on a named SSH Docker context, the existing **Attach directory** control accepts literal server-side paths, verifies the ordered files through the pinned read-only helper, shows the server/project/path review with **Cancel** selected by default, and persists metadata only. Local and explicit local-source workflows remain unchanged. Server registrations can be selected, opened in Remote Compose/Source, and unregistered without Docker resources; unsupported host-only or non-SSH endpoints fail closed.
- The same explicit on-server review is used for Compose `up`, `down`, `start`, `stop`, `restart`, `ps`, and `logs` from the main Compose toolbar, Actions menu, and shortcuts. Fresh discovery and private-registry checks re-run before dispatch.

### Fixed

- SSH Compose operations no longer fail with the local-binding error before their server review. Remote `Ps` uses the existing metadata whitelist instead of exposing raw command arguments, and server-side Up/Down keep orphan removal disabled even when the server environment enables it.
- Remote file and operation validation fails closed when the endpoint, project, ordered files, lifecycle eligibility, or private registry changes.

## 1.4.0 — 2026-12-18

### Added

- Route Docker Engine resource operations through the official Go SDK with endpoint-pinned local and SSH transports; BuildKit image builds preserve the existing context, ignore-file, registry-auth, streaming and cancellation behavior.
- Show Build Cache details in Disk Usage when Engine data omits them, using the selected Buildx builder. Add a separate confirmation-gated action that prunes only the default dangling-cache scope for that builder; in-use records are retained, `--all` is not set, and no images, containers, volumes or networks are pruned.

### Changed

- Compose Up pulls images missing from the selected daemon (`--pull missing`) while keeping automatic builds disabled (`--no-build`); Build remains explicit.
- Keep Docker CLI for Compose orchestration and context management, and Buildx CLI for cache reporting/pruning; Engine resource operations use the Go SDK.

## 1.3.0 — 2026-12-14

### Added

- Compact ASCII whale alongside the header name/version, plus a read-only Linux host CPU/RAM monitor with labelled icons. SSH samples the selected host; unsupported transports/platforms show unavailable rather than container totals. Metrics are independent of resource polling and never gate list loading. See `docs/host-monitor.md` for sources, sampling and local socket-proxy limitations.

### Changed

- Refresh/loading performance: completion-relative configurable TUI polling (local 3s / SSH 10s by default, `--refresh-interval 0` for manual-only resource polling), freshness-aware section revisits, progressive container/image metadata, and bounded shared read snapshots. Existing endpoint checks and fresh mutation validation remain mandatory. See `docs/remote-performance.md` for scope and verification limits.
- Calm refresh: background reads no longer blink a status badge or replace current health/ports/usage with temporary unknown values. A short first-load hold publishes fast metadata atomically; slow metadata uses quiet placeholders. Unchanged data keeps an identical view.
- Updated installation/usage guides and regenerated all five gallery captures from the exact v1.3.0 Linux archive payload.

### Fixed

- Reconcile caches after failed/cancelled remote Compose operations and late completions, and queue authoritative refreshes after source Save/Create so old in-flight lists cannot overwrite new source registrations.
- Repeated load errors use bounded completion-relative backoff; one cancellable poll timer avoids accumulating redundant sleeping refresh timers.

## 1.2.2 — 2026-12-14

### Fixed

- Online installation no longer aborts when the destination (typically `~/.local/bin`) already exists with group/world write bits — the case behind `Not installed: bin-dir must be owned by this user and not group/world writable`. The installer now **tightens a user-owned destination to mode `0700` and reports** `Secured install directory (mode 0700): <path>`, creates missing destinations private, and keeps refusing non-owned or symlinked locations. If tightening fails, the error names the directory and the exact `chmod 700` fix. Notes: tightening removes group/other access to the whole destination directory; use a dedicated `--bin-dir` if you intentionally share that directory.

## 1.2.1 — 2026-12-14

### Fixed

- **Online installation from the v1.2.0 release failed closed** with `Not installed: release download/verification failed`: its published `SHA256SUMS` listed only the six archives and `manifest.json`, while `install-online.py` / `install-online.ps1` verify `install.py`, `release.py` (and `install.ps1`) through that same checksum file. v1.2.0 assets remain unchanged and its online helpers will keep failing; use **v1.2.1 or newer** for online installation. Manual archive installation from v1.2.0 is unaffected.
- `scripts/release.py` gains `--refresh-checksums`, which rewrites `SHA256SUMS` over every shipped asset after release helpers are copied, with regression tests proving installer-verification coverage and rejecting unsafe/empty layouts. The release checklist now runs it before uploading.

## 1.2.0 — 2026-12-14

### Added

- **Connections manager (F2):** session-only selection of existing local/SSH Docker Contexts with read-only Test and explicit Connect; never runs `docker context use` or changes the Docker CLI default.
- **Add/Edit/Remove SSH connections:** create and update reviewed connection metadata (name fixed on edit), default-Cancel review dialogs, and metadata-only removal with default/app-active/current-context protections. No passwords or private keys are stored; authentication stays in OpenSSH (keys/agent/host verification).
- **Remember Last Server:** after a successful SSH connect, an implicit Local/default launch offers **Connect now? Yes / No** (default No). History stores only the connection name + identity, is written only on success, and clears when switching to Local. Explicit CLI/environment endpoint choices suppress the offer.
- **Compose on the SSH server:** for discovered SSH projects without a local association, an explicit remote mode reads/edits the project's Compose files over SSH and runs fixed `docker compose` verbs (`up/down/start/stop/restart/ps/logs`) on the server. Save never runs lifecycle commands; every verb shows server, project, directory, ordered files and verb before a default-Cancel approval.
- Embedded POSIX Python3 helper for remote file I/O (sent over SSH, no installation or daemon, no unsafe SFTP fallback): descriptor-rooted no-follow access, streaming byte limits, opened-version conflict checks, permission-preserving inode-stable no-ops, exclusive staging with verified publication and unique retained backups. Unavailable server support fails closed.
- A dark execution/connections architecture diagram (`docs/architecture.svg`) and updated README/INSTALL coverage: requirements, trust boundaries and limits for remote Compose and PATH registration.

### Fixed

- Mouse clicks in Connections were silently dropped after no-op Home/End navigation or clicking an already-selected row (Bubble Tea retains `lastView.OnMouse` for equal views); stale-hit protections for real transitions remain unchanged.
- Release source fingerprints now include the embedded `remote_helper.py` build input.

### Compatibility

- Remote Compose editing requires the server's Python3 (`-I -S`, POSIX dirfd/no-follow/replace/fsync) and Docker Compose; unsupported servers fail closed. Remote source limits: strict absolute ASCII paths, ≤16 files, 2 MiB/file, 3 MiB wire, 256 KiB interactive editor input.
- Remote Save is compare-before-replace with conflict detection and unique server backups (`.dockdock-backup-*`)—not hostile same-user CAS or a crash-atomic multi-file transaction. Timeout/disconnect may leave publication uncertain; keep the dirty buffer and inspect backups before retrying.
- Native Docker/TUI runtime coverage remains Linux/amd64; hosted CI now runs native Go unit tests on Windows in addition to Linux/macOS, but macOS/Windows Docker/TUI runtime and Windows ACL/registry certification need real hosts. Previous release tags and assets are unchanged.

## 1.1.0 — 2026-12-13

### Added

- Automatically register the installer-selected directory in user PATH by default: supported Bash/Zsh/Fish startup files on Linux/macOS and User PATH on Windows.
- Add `--no-path` / `-NoPath` opt-outs, retain explicit upgrade intent and existing Windows `-AddToUserPath` compatibility, and preserve unrelated PATH/profile content.
- Show the canonical ASCII whale, verified installed version and concise installation/PATH/next-step summary without re-executing the promoted target.

### Compatibility

Automatic PATH registration is a new installer default; current terminals may still require reopening. Published v1.0.2 assets are unchanged and keep their older manual/opt-in behavior. Hosted native installer/unit checks remain distinct from actual Windows registry/ACL and native Docker/TUI coverage.

## 1.0.2 — 2026-12-11

### Fixed

- Fill selected table rows across their complete hit area, including secondary lines and padding; preserve lifecycle foreground colors without slate-background gaps.
- Match sidebar focus to its two-line clickable tile and give focused disabled Actions a visible selection without enabling them.
- Highlight only the active form input and show the Compose editor caret only while text owns focus; Save/Cancel focus does not edit source.
- Fill selected source-picker rows through long and wide filename truncation.

### Changed

- Refresh the compact four-image README gallery with actual read-only Docling, Mailpit and Elasticsearch sessions.

### Distribution

Six Linux/macOS/Windows amd64/arm64 archives and checksum-bound installation helpers. Previous release tags and assets remain unchanged. Native Docker/TUI coverage remains Linux/amd64; cross-builds and installer smoke are not native Windows/macOS application certification.

## 1.0.1 — 2026-12-10

### Fixed

- Preserve multiline Compose paste from terminals that send lone carriage returns. Existing CRLF pairs, indentation, Unicode, and literal backslash sequences are retained; paste still requires an explicit Save and never runs Compose Up.
- Improve resource-information readability in tables, Selected, Inspect, and Stats with kind-specific labels, individual port bindings, bounded consumer lists, and adaptive panel sizing.
- Preserve legitimate hexadecimal resource names and keep core fields/metadata warnings visible when Selected has limited vertical space.
- Apply state-aware action availability consistently across menus, shortcuts, toolbars and confirmations.
- Fix compatible CI fixtures for current branding and action availability without weakening legacy compatibility coverage.

### Changed

- Human-facing CLI and dashboard versions now include one `v` prefix: `dockdock v1.0.1`. Snapshot and manifest versions remain numeric: `1.0.1`.
- Newly built archives use `dockdock_v1.0.1_OS_ARCH.ext`. Automation that parses `--version` or constructs archive filenames must account for the new prefix.
- Offline installers recognize both legacy no-`v` and new single-`v` version output while retaining existing validation and replacement guards.
- Add review-before-run online bootstraps for Unix/Python and Windows/PowerShell, with same-release checksum verification and explicit version pinning.
- Render the supplied whale faithfully as a 52×18 terminal logo while preserving strict machine-readable version output.
- Keep the screenshot gallery to four focused, actual terminal captures.

### Distribution status

Release documentation targets v1.0.1 archives and standalone installers; the published v1.0.0 tag and assets remain unchanged. Historical native installer/CI results are not confirmation of this commit's native checks. Cross-builds and installer smoke do not establish native Windows/macOS Docker/TUI behavior or Windows private-registry ACL safety. See [INSTALL.md](INSTALL.md#platform-coverage-and-limitations).

## 1.0.0

- Initial public release.
