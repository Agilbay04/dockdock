# dockdock

<p align="center">
  <img src="assets/branding/logo-transparent.png" width="280" alt="dockdock pixel-art logo">
</p>

A mouse-enabled terminal dashboard for Docker containers, Compose projects, images, volumes and networks. One Go binary, no browser, web server or background service. Engine operations use the **official Docker Go SDK** (`github.com/moby/moby/client` and BuildKit) over your selected endpoint (Unix socket, Windows named pipe, or SSH), while Compose orchestration, context management, and remote file editing use the Docker CLI / OpenSSH.

**Quick navigation**

- [Install and run](#install-and-run)
- [Screenshots](#screenshots)
- [How dockdock works](#how-dockdock-works)
- [Connections](#connections)
- [Workflows](#workflows)
- [Keyboard and mouse](#keyboard-and-mouse)
- [Safety and privacy](#safety-and-privacy)
- [Read-only CLI](#read-only-cli)
- [Development and CI](#development-and-ci)

## Install and run

### Quick per-user installation (download → review → run)

No Go, clone, administrator access, or package-manager setup is needed for
**installing**. The installer does not install Docker; running resource-management
features still requires a separately configured Docker CLI and engine.

**Linux / macOS — Bash or Zsh, Python 3.9+ required at install time:**

```sh
curl --fail --location --proto '=https' --output install-online.py https://github.com/Agilbay04/dockdock/releases/latest/download/install-online.py
python3 ./install-online.py
```

**Windows — Windows PowerShell 5.1+ (normal, not Administrator):**

```powershell
Invoke-WebRequest -UseBasicParsing -Uri 'https://github.com/Agilbay04/dockdock/releases/latest/download/install-online.ps1' -OutFile '.\install-online.ps1'
.\install-online.ps1
```

Pause between the commands to review the saved script if desired. Never pipe a
network response into a shell. Respect execution policy/SmartScreen/Gatekeeper;
if scripts are blocked, use the manual method rather than bypassing policy.
The bootstrap resolves the latest stable release **once**, then verifies the
same-release manifest, archive and offline helpers against `SHA256SUMS` before
running the audited offline installer. Checksums are same-origin integrity, not
independent signatures. Legacy v1.0.0 filenames and newer `v`-prefixed filenames
are supported.

Default locations: `~/.local/bin/dockdock` (Linux/macOS) and
`$env:LOCALAPPDATA\dockdock\bin\dockdock.exe` (Windows). Existing executables are
refused; use `--force` / `-Force` only for an intentional upgrade. Pin a release
with `--version v1.5.0` / `-Version v1.5.0`.

### PATH and completion output

**v1.5.0 installers:**

- **Linux/macOS:** automatically configure supported Bash, Zsh or Fish startup
  files for the selected user bin directory. Existing content is preserved;
  repeated setup is idempotent. `--no-path` skips profile changes.
- **Windows:** automatically update **User PATH**, never Machine PATH.
  `-NoPath` or `-AddToUserPath:$false` skips registration.
- **Completion:** print the canonical ASCII whale, verified installed version,
  install location, PATH result and next step—once, without executing the
  installed binary again for decoration.

Reopen the terminal after persistent PATH setup. Completely quit/reopen Windows
Terminal or VS Code, not just a tab; an installer cannot update its parent shell.
Use the printed full-path command if an alias or older executable shadows it.

The download commands above select the latest stable release. Pinning an older
v1.0.x release retains that helper's original completion output and Unix manual
PATH behavior; previous release assets are never replaced.

- [Quick-install options, full-path verification and PATH setup](INSTALL.md#quick-online-installation)
- [Manual installation, no Python](INSTALL.md#manual-installation-no-python)
- [Troubleshooting](INSTALL.md#if-a-command-does-not-work)
- [Upgrade / uninstall](INSTALL.md#upgrade)

After installation and PATH setup:

```sh
dockdock --version
dockdock --check
dockdock
```

Requires Docker CLI on PATH, access to a running engine, and an interactive terminal. Compose actions also require the `docker compose` plugin. The Buildx plugin is optional; it supplies builder-cache details when the Engine API omits them and powers the explicit cache-prune action. Help/version work without Docker. Minimum dashboard size: **76×22**; **144×42 or larger** is recommended. Full confirmation text must fit before an operation can execute.

The CI matrix covers native Linux/macOS unit, race, vet and offline installer checks, plus native Windows build/installer smoke. Six-target cross-builds do not establish runtime on every target. This does not claim native macOS/Windows Docker or terminal behavior, Windows private-registry ACL safety, or runtime coverage for every architecture. Assets are unsigned; macOS assets are not notarized.

## Screenshots

### SSH Compose in v1.5.0

**Attach directory** reviews the named SSH server and ordered Compose files. Cancel is selected by default; approval registers private metadata without uploading files or changing Docker resources.

![SSH Attach review with Cancel selected](docs/screenshots/compose-ssh/01-attach-review.png)

[See all four SSH Compose screenshots](docs/screenshots/compose-ssh/README.md), captured from the Linux candidate in an isolated PTY with synthetic Docker and SSH responses.

### Historical v1.4.0 gallery

Seven screenshots of **dockdock v1.4.0** captured directly from GNOME Terminal. The five Docker resource views show the owner's existing local resources; the Compose preview and editor use a neutral sample source. Counts and host CPU/RAM are observations from the resource-view session. [Capture index](docs/screenshots/README.md).

**Containers** — the live inventory with the running, healthy ceki-ceki container selected.

![Containers dashboard in a native terminal](docs/screenshots/containers.png)

**Disk Usage** — Docker-reported sizes and reclaimable space. The prune control is visible but was not invoked.

![Read-only Disk Usage snapshot](docs/screenshots/disk-usage.png)

**Compose source preview** — inspect a neutral Compose file before editing; its private scratch path is redacted.

![Compose source preview](docs/screenshots/compose-preview.png)

**Compose source editor** — an unsaved change in the same sample; saving is explicit and does not apply the project.

![Compose source editor with an unsaved change](docs/screenshots/compose-edit.png)

<details>
<summary>Actions, Images and Inspect</summary>

**Actions** — available and disabled actions for a running container; this is a menu, not an executed operation.

![Contextual Actions menu](docs/screenshots/actions.png)

**Images** — current image references, sizes and container usage, including Mailpit used by an exited container.

![Images view and usage summary](docs/screenshots/images.png)

**Inspect** — read-only ceki-ceki identity, image, running/healthy state and loopback port.

![Container Inspect view](docs/screenshots/inspect.png)

</details>

## How dockdock works

The execution path follows the operation: the official Go SDK handles Docker
Engine APIs and BuildKit builds; Docker CLI handles Compose orchestration and
context management; Buildx CLI supplies the selected builder's cache details
when Engine omits them and runs the separately confirmed cache prune. Compose
Up pulls images missing from the selected daemon (`--pull missing`) but does not
build automatically (`--no-build`); Build remains a separate action. SSH
connections and on-server Compose editing remain explicit, session-scoped
workflows.

![dockdock execution and connection paths](docs/architecture.svg)

Startup flow: **CLI/environment/configured endpoint → optional last-server
offer (Yes / No, default No) → bounded connection check → pinned session
endpoint → dashboard**. Remembered history never connects by itself; a failed
attempt keeps the current endpoint.

- **Engine requests:** dockdock communicates with the selected Docker daemon via
  the official Docker Go SDK (`moby/client` and BuildKit) over the pinned
  endpoint transport (Unix socket, Windows named pipe, or OpenSSH tunnel).
  Compose orchestration and context management use the local Docker CLI;
  Buildx CLI is limited here to selected-builder cache inspection/pruning.
  CLI arguments are passed without a local shell.
  The separate remote Compose channel executes fixed commands over OpenSSH.
  SSH execution crosses the server's shell boundary: remote arguments must be
  validated and quoted; local argv alone does not prevent remote injection.
- **Explicit endpoint selection:** startup follows CLI options, environment and
  the configured Docker context. An in-app connection changes only dockdock's
  own session—it never runs
  `docker context use` or alters the Docker CLI default.
- **SSH connections:** a saved connection is a Docker
  Context (name + endpoint metadata in `~/.docker/contexts/`). Authentication
  rides the existing OpenSSH setup—keys, agent and host verification; dockdock
  stores no passwords or private keys.
- **Compose on a server:** compose files live with the
  project on the server, so remote edit and `docker compose` run **on the
  server** through an SSH channel. Locally attached projects keep their local
  behavior. Bind-mount paths always refer to the daemon's host filesystem.
- **Every confirmation names its target:** actions display the active endpoint,
  and switching servers clears cached state first.

## Connections

The Connections manager adds session-scoped selection of existing Docker
contexts, SSH connection creation and removal of unused context metadata.
Open it with **F2** or **Connections** in the sidebar. Test before connecting;
the selected endpoint stays visible and switching clears old resource state.
It never runs `docker context use` or silently changes the Docker CLI default.

**Add SSH** stores a name, hostname/SSH alias, optional user and port in a Docker
context after explicit review. It does not store passwords or copy private keys.
**Edit** changes the host, user and port after a default-Cancel review. The name
is immutable in this version; switch away from an active connection before
editing it. These are local Docker Context metadata changes, not edits to the
server's SSH configuration.
**Remove** has an OK/Cancel confirmation (Cancel by default), protects the default
and active contexts, and removes local context metadata only—not SSH files,
containers, volumes or server data. Removing a context also affects other tools
and Docker CLI commands that use the same local configuration directory. Avoid
editing/removing the same context concurrently from other tools: removal checks
are not an atomic compare-and-delete transaction across Docker CLI processes.

SSH authentication and host verification follow the existing OpenSSH setup;
prepare keys/agent and verify the server outside the TUI. Password-only SSH is
unsupported: captured requests are noninteractive and bounded. Contexts live in Docker's configuration directory
(`~/.docker/contexts/` by default, or the selected `DOCKER_CONFIG` directory).
Remember Last Server uses an explicit startup prompt (default No), never silent
auto-connect. No credential store is added.

**Remember Last Server** stores only the last successful SSH context's name and
identity, in private `dockdock/last-connection.json` beside the project registry.
An implicit Local/default launch may offer **Connect now? Yes / No**, default
**No**. Test and failed connections do not update history; switching to Local
clears it. Explicit CLI/environment endpoint choices suppress the offer, even
when explicitly selecting `default`. Missing or changed context definitions do
not authorize an automatic connection. Native Windows private-state persistence
currently fails closed where the required ownership/privacy checks are
unavailable; do not infer native support from cross-builds.

For remote Compose, discovered server paths are not local-file authority.
An explicit local association keeps local editing/Compose-CLI behavior. The
separate, opt-in **Edit remote / Compose on server** flow runs on the server and
never silently falls back to a local file with the same path. Save and apply
remain separate approvals; bind-mount paths refer to the daemon's host.
Multi-server concurrent dashboards and arbitrary remote-shell UI remain out of
scope.

### Compose on the SSH server

For a project registered on the SSH server via **Attach directory**, or a
discovered SSH project without a local source association, **Source** / `e`
opens an explicit remote mode identifying the server and paths.
Choose **Edit remote**, opt into preview, then Edit and Save. File operations use
a fixed helper embedded in dockdock and sent over SSH; Compose contents are not
downloaded into client-side transfer files. Save does not run Up, restart or
rebuild. Choose **Up / Down / Start / Stop / Restart / Ps / Logs** separately and
review the server, project, directory, ordered files and verb before approval.
Lifecycle commands execute the server's `docker compose`, not the local Compose
plugin. If a live project with the same name reports different paths from the
server registration, Compose actions are blocked rather than targeting it.
Explicit local associations keep the existing local-file workflow.

Requirements and limits:

- The client needs OpenSSH with keys/agent ready and the host key verified.
  The server needs a POSIX-compatible shell, Docker Compose and **Python 3** with
  isolated `-I -S` operation and the required POSIX directory-handle/no-follow,
  nonblocking, replace and fsync APIs. dockdock installs no server package or
  daemon; unavailable capabilities fail closed without an unsafe SFTP fallback.
- Remote source paths are strict absolute ASCII paths, at most 512 bytes, with
  at most 16 ordered files. Paths containing spaces, shell metacharacters,
  traversal, symlinked components or nonregular/hardlinked files are refused.
  Remote transfer is capped at 2 MiB per file and 3 MiB per request/response;
  interactive editor text input retains the 256 KiB editor limit.
- Save checks the opened version against current remote bytes and file identity,
  preserves validated ownership/permissions and leaves no-op files inode-stable.
  Changed saves verify an exclusively created stage before replacement and
  retain a uniquely named `.dockdock-backup-*` on the server. Existing backup
  names are not overwritten. Source and backup files may contain secrets.
- A timeout/disconnect or failed readback may leave a publication outcome
  uncertain. Keep the dirty buffer, reopen source and inspect server backups
  before retrying. dockdock does not blindly delete/restore a target that a
  concurrent writer may have changed. Interrupted stages/backups may require
  manual inspection; compare-before-replace is not hostile-writer atomic CAS or
  a crash-atomic multi-file transaction.
- Bind-mount paths and relative Compose resources are interpreted on the server.
  This is not remote directory browsing, arbitrary shell execution or deployment
  of an undiscovered project. A project removed by Down may disappear from
  discovery until recreated on the server.

## Workflows

| Section | Operations |
| --- | --- |
| Containers | List/filter/inspect existing containers; start/stop/restart, pause/unpause, rename, interactive Exec/Shell, opt-in logs/stats, non-force removal. **No Create/Run-new container flow.** |
| Compose | Discover existing projects; Up (pull missing images, no implicit build)/Down, start/stop/restart, pull/build, Ps/logs, interactive service Exec, explicit local-source association, Unregister, source preview/edit. |
| Images | Inspect, pull/push, local build, tag, history, exact-reference removal. |
| Volumes | Inspect, create with explicit driver/options, remove. |
| Networks | Inspect, create, connect/disconnect containers, remove; built-in networks are protected. |

Click **Actions** for the selected section's operations. Image Pull/Build and volume/network Create need no selected row. Registry operations reuse Docker authentication; dockdock does not implement login. **Disk Usage**, below Help in the sidebar or browse-only `g`, opens a Docker/Buildx usage summary with Refresh, scrolling and Close. Build Cache uses Buildx data when the Engine does not report it. Refresh is read-only; **Prune Builder Cache** prunes only the selected builder's default dangling-cache scope after confirmation; in-use records are retained and `--all` is not set. Docker's sizes/reclaimable values are not a host-capacity estimate.

Container lifecycle, health and ports are separate: running does not mean healthy. Health includes healthy/unhealthy/starting/no-healthcheck/unknown; ports retain host IP, port and protocol, with exposed-only distinguished from unavailable metadata. Image usage matches exact full image IDs across all containers, including stopped containers; incomplete collection means **Unknown**, never Unused. These non-atomic observations are not removal guarantees. Refresh/reopen details to update snapshots.

## Compose source: read, edit, save, apply separately

For an existing discovered project, click **Source**, choose Preview/Edit in Actions, or press `e`. Opening the picker shows ordered file paths, not raw contents. Explicit **Preview** opts into bounded raw text, which can contain secrets. Remote daemon paths may not exist locally: the picker reports unavailable source instead of inventing content. **Attach existing** lets you approve an existing absolute local directory and an ordered JSON filename array such as `["compose.yaml","override.yaml"]`; it creates no Docker project and never runs Up.

Preview → **Edit** opens a multiline UTF-8 editor with display-only best-effort YAML/JSON syntax coloring. No `.env` is read, variables are not expanded, and highlighting is not Compose schema validation. Paste, arrows, Home/End, Ctrl+Home/End and whole-grapheme deletion support Unicode and CRLF. Tab/Shift+Tab moves focus among text, Save and Cancel; visible focus and line/column identify the active control.

**Save is explicit**: click Save, focus Save and Enter, or press Ctrl+S. Saving does not run Up, restart or rebuild. Esc/Cancel requests close; dirty text asks whether to discard, defaulting to keeping edits. Source Ctrl+C also requests guarded close. Apply lifecycle changes separately after reviewing their confirmation.

### Source safety and local metadata

- In local-file mode, existing source files must be local regular non-symlink UTF-8 files, at most **256 KiB**. Symlinked/unavailable paths need a materialized local copy. Local Save validates one YAML mapping document, not Compose semantics. The separate remote channel has the prerequisites and limits described above.
- Reads/saves authorize the captured project, pinned endpoint, directory and **ordered file list** against fresh discovery or an explicit private binding. Merely displaying a daemon-label path does not authorize reading it.
- Save preserves Unix permission bits, uses a private same-directory temporary file and atomic replacement, and rechecks fingerprint, file identity and source binding. Conflicts keep dirty text; no-op Save preserves the inode. This is not hostile-writer compare-and-swap. Ownership, ACLs and xattrs are not migrated; avoid concurrent replacement of source files/directories.
- Explicit associations store only approved name/endpoint/path metadata, not YAML, `.env`, buffers or operation inputs. The file is `dockdock/projects.json` under `$XDG_CONFIG_HOME` or the OS user-config directory. Startup lookup is read-only; approved associations remain after Down. Private Unix `0600` validation is retained; Windows ACL/native persistence is unverified.

## Compose Attach/Create

Two separate Compose actions are available; neither starts Docker resources:

- **Attach directory** / browse-only `A`: enter a project name, an existing absolute directory and ordered existing Compose files. With a local connection these are local paths; with a supported named SSH context they are paths on that server. No running or discovered project is required. Review the location and ordered files (**Cancel** is the default). Approval stores only the private binding: no upload, server write, or Docker resource changes. The row stays available after refresh and restart; **Source** and supported Compose actions use the registered location.
- **Create Compose** / browse-only `n`: review a project name and a **new, nonexistent directory** beneath an existing trusted parent; approval opens the syntax-highlighted multiline editor directly. No directory/file is written until explicit **Save**. Save creates the approved local directory and `compose.yaml`, plus private binding metadata; cancel/discard before Save leaves nothing. Review partial-save errors rather than assuming rollback. No Up, pull or build follows Save.

### Absolute directory input examples

For local paths, enter or paste the **literal full path**, without shell quotes. The directory inputs do not expand `~`, `$HOME`, environment variables or shell expressions. Spaces are accepted in local paths; for example `/home/alex/projects/demo stack`. Examples are hints only, never prefilled values or instructions to create a directory.

| Local OS | Absolute directory example |
| --- | --- |
| Linux | `/home/alex/projects/demo-stack` |
| macOS | `/Users/alex/projects/demo-stack` |
| Windows | `C:\Users\alex\projects\demo-stack` |

For SSH Attach, use a clean absolute POSIX directory such as `/srv/demo` and 1–16 files inside it, for example `["compose.yaml","compose.prod.yaml"]`. The server helper accepts literal path components using ASCII letters, digits, `.`, `_`, `+`, or `-` (no leading `-`, spaces, symlinks, `.` or `..` components). It verifies the existing regular files over noninteractive OpenSSH using server Python 3 with POSIX filesystem support; it does not read file contents during Attach. An SSH `DOCKER_HOST` override needs a named context selected in **Connections** instead. Unsupported endpoints and failed SSH checks never fall back to local paths.

Selected-project **Source → Attach existing** remains an explicit local association wherever offered; the local paths must already exist and symlink parents are rejected. **Create Compose** remains local: the parent must already exist and the target directory must not exist. Nothing is created from a hint or from Review; the approved draft requires explicit editor Save. The local path examples are not a claim of native macOS/Windows runtime verification.

### Unregister is not Down

Select a registered Compose row, then click **Unregister** (toolbar or Actions), press browse-only `d`, or press Delete. Review the captured project/directory and choose **OK / Cancel**, default Cancel. **Unregister removes only that exact private registration for the selected endpoint**. It does not delete Compose files, directories, containers, networks, images or volumes, and never invokes Docker Up/Down or removal commands. Other registrations are preserved; an empty private registry is retained.

Broken registrations can be unregistered even if their directory/files are missing or their YAML is invalid. Running projects can also be unregistered: Docker discovery may keep the row visible, now **discovered**, without an explicit private association. A discovered-only project has no private registration to remove; dockdock explains this instead of inventing one. A changed endpoint, binding or registry requires a fresh review.

**Down** is separate: it stops/removes the project's Docker containers/networks while preserving volumes, images, orphans and the private registration. Containers remain existing-only with no Create/Run-new action. New Compose drafts do not write files until Save, and source operations never imply Up.

## Refresh and host monitor

Resource polling defaults to **3s local / 10s SSH**; `--refresh-interval 15s`
changes it and `--refresh-interval 0` makes resource refresh manual-only.
Background reads are silent, without a read badge; manual Refresh uses quiet
status text. First loads hold briefly (~250ms) for metadata, then use pending
placeholders on slow links; failures back off. The independent **5s** header
monitor continues even with resource polling disabled. CPU/RAM measure Linux
hosts only: local Unix sockets read the client host, which may differ from a
proxied daemon or Docker VM. SSH sampling uses the selected host and existing
keys/agent and host verification. Optional OpenSSH ControlMaster reuse stays
under your control. See [Refresh and remote performance](docs/remote-performance.md)
and [Header host monitor](docs/host-monitor.md) for limits and troubleshooting.

## Keyboard and mouse

Click sidebar rows, resource rows, buttons, forms and dialogs. Row actions bind the rendered stable identity, not a new row index after refresh.

| Scope | Keys |
| --- | --- |
| Browse | ↑/↓ or k/j select; Tab/Shift+Tab switch sections; `1` Containers, `2` Compose, `3` Images, `4` Volumes, `5` Networks |
| Common | `/` search; Enter inspect; `a` Actions; `r` refresh; `?` scrollable Help; `g` Disk Usage; `q` / Ctrl+C quit outside inputs/source |
| Containers | `s/S/R` start/stop/restart, `d` / Delete remove stopped, `l` logs, `t` stats, `x` Exec |
| Compose | `d` / Delete Unregister (metadata only), `A` Attach directory, `n` Create Compose, `u/D` Up/Down, `p` Ps, `l` logs, `x` service Exec, `e` Source, `s/S/R` start/stop/restart, `P/B` pull/build |
| Images | `p` or `n` Pull, `h` History, `b` Build, `T` Tag, `P` Push, `d` / Delete remove exact reference |
| Volumes / Networks | `n` Create; `d` / Delete Remove; Networks `c/C` connect/disconnect |
| Output panes | ↑↓/jk, PgUp/PgDn, Home/End, mouse wheel; scrollbar track clicks page; Refresh/Close where offered |

Search shows its focus: Enter/Tab accepts and blurs, Esc clears/blurs; a resource/sidebar/toolbar click blurs without clearing. Printable shortcuts remain text in focused inputs. Inputs support carets, middle insertion, Home/End, paste and horizontal scrolling; structured arguments are JSON arrays, not shell commands.

Every mutation uses **OK / Cancel**, default Cancel. Keyboard focus—not mouse hover—determines Enter's action. Esc cancels; typing/paste cannot approve. Interactive Exec hands the terminal to Docker and restores the dashboard afterward; a confirmed shell inside a container is distinct from host-shell parsing.

## Safety and privacy

Docker commands use argv arrays, never a host shell. Endpoint precedence is explicit `--context`, `DOCKER_CONTEXT`, `DOCKER_HOST`, then active context. Requests pin endpoint/environment and refuse changed context definitions; concurrent external configuration changes can still race execution.

No global `docker system prune`, force resource removal or container volume deletion is offered. Disk Usage has a separate, confirmation-gated action for the selected builder's default dangling-cache scope; in-use records are retained and `--all` is not set. Running/unknown-state container removal is refused. Image deletion rechecks the exact displayed tag's full image ID. Compose Down preserves volumes, images, orphans and explicit source associations (`down --timeout 10`, no `--volumes`). Captured confirmations survive refresh and resist stale/double submission. Bounded, cancellable operations do not guarantee daemon-side rollback after timeout: refresh before retrying.

Whitelisted resource details omit environment values, arbitrary labels and raw inspect documents. **Opt-in logs and raw Compose source may expose application secrets in terminal scrollback.** Build contexts and Compose files are executable user-selected inputs, not sandboxed content. Rendering sanitizes terminal controls; no sanitizer makes a Docker operation safe against a hostile daemon or unsafe workload. See [SECURITY.md](SECURITY.md).

## Read-only CLI

```sh
dockdock --help
dockdock --version
dockdock --check
dockdock --snapshot containers
dockdock --snapshot images
dockdock --snapshot volumes
dockdock --snapshot networks
dockdock --snapshot compose
dockdock --context default --check
```

These modes need no TTY. Exit codes: 0 success, 1 runtime/readiness failure, 2 invalid arguments. Snapshots contain whitelisted resource JSON and metadata availability; logs/stats/details are bounded opt-in snapshots, not streams.

## Development and CI

From a source checkout, use Go matching `go.mod` on PATH:

```sh
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go test ./internal/tui -run '^$' -bench BenchmarkDashboardRender -benchmem
go build -trimpath -o bin/dockdock ./cmd/dockdock
```

Unit tests use injected backends/subprocesses and disposable files; no Docker daemon is required. CLI orchestration lives in `internal/app`, Docker operations and guarded source I/O in `internal/docker`, interaction/rendering in `internal/tui`; shared leaves are `internal/safetext` and `internal/buildinfo`. See `internal/README.md` for the architecture.

Actions runs on main pushes, pull requests and manual dispatch. Hosted checks cover formatting, tests/race/vet on Linux/macOS, secret and vulnerability scanning, six-target cross-builds and temporary-destination installer checks. The Windows lane includes native Go tests/vet and build/install smoke; this is not a passing application security-suite/ACL certification or Docker/TUI validation. CI does not publish, tag, upload releases or require project secrets; releases are published separately. See [CONTRIBUTING.md](CONTRIBUTING.md) for gates and [INSTALL.md](INSTALL.md) for packaging.
