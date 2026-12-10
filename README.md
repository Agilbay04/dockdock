# dockdock

A mouse-enabled terminal dashboard for Docker containers, Compose projects, images, volumes and networks. One Go binary, no browser, web server or background service. Communication is **dockdock → Docker CLI → your selected Docker daemon**; dockdock does not use a Docker SDK or install Docker.

## Install and run

Start with the complete guide for **your OS**, and follow its steps in order:

- **[Windows — PowerShell](INSTALL.md#windows--powershell):** guided OS/CPU selection, ZIP download/checksum, executable placement, current-session PATH, persistent **User PATH**, and verification in a reopened terminal.
- **[Linux — Bash/Zsh](INSTALL.md#linux--bash-or-zsh):** download/checksum/install without sudo, session PATH, and the correct shell startup file.
- **[macOS — Zsh/Bash](INSTALL.md#macos--zsh-or-bash):** Apple Silicon/Intel selection, checksum/install, shell-specific persistent PATH, and OS security caveats.

End users do **not** need Go, a repository clone, or Python for the recommended manual installation. All examples use the published [v1.0.0 release](https://github.com/Agilbay04/dockdock/releases/tag/v1.0.0). [INSTALL.md](INSTALL.md) also covers optional reviewed installers, troubleshooting, upgrades, uninstall, and platform limitations.

**Run the following only after installation and PATH setup are complete**, in the terminal described by your OS guide. If `dockdock` is not found, use the [file-versus-PATH troubleshooting steps](INSTALL.md#if-a-command-does-not-work)—do not treat a folder path as a command.

```sh
dockdock --version
dockdock --check
dockdock
```

Requires Docker CLI on PATH, access to a running engine, and an interactive terminal. Compose actions also require the `docker compose` plugin. Help/version work without Docker. Minimum dashboard size: **76×22**; **144×42 or larger** is recommended. Full confirmation text must fit before an operation can execute.

Linux/amd64 has real Docker/terminal runtime coverage. Hosted CI passes native Linux/macOS unit, race, vet and Unix installer checks, plus native Windows build/installer smoke. This does not establish native macOS/Windows Docker or terminal behavior, Windows private-registry ACL safety, or runtime coverage for every architecture. Assets are unsigned; macOS assets are not notarized.

## Screenshots

**64 actual terminal captures** cover all five resource dashboards, all **36 Actions-menu entries**, and Compose source/editor/draft, search, help, scrollbars, Disk Usage and compact-layout views. These are rasterized cells from dockdock v1.0.0 running against disposable demo resources, not design mockups. Personal local paths are visibly redacted; resource values reflect the captured session.

**Read the stage captions:** mutation screenshots show input forms or confirmation reviews, not proof that those mutations ran. Interactive Exec screenshots show setup forms, not an active shell. Compose source edits/drafts shown here are unsaved. Read-only panes show actual captured output; Disk Usage and sidebar counts describe the connected demo host, not fixture-only totals.

[Browse the complete screenshot index and action checklist](docs/screenshots/README.md).

![Containers dashboard — actual terminal capture](docs/screenshots/containers.png)

<details>
<summary>Other resource dashboards — 4 captures</summary>

**Compose dashboard** — dashboard.

![Compose dashboard — dashboard](docs/screenshots/compose.png)

**Images dashboard** — dashboard.

![Images dashboard — dashboard](docs/screenshots/images.png)

**Volumes dashboard** — dashboard.

![Volumes dashboard — dashboard](docs/screenshots/volumes.png)

**Networks dashboard** — dashboard.

![Networks dashboard — dashboard](docs/screenshots/networks.png)

</details>

<details>
<summary>Containers — 12 captures</summary>

**Containers action menu** — menu.

![Containers action menu — menu](docs/screenshots/containers-actions.png)

**Inspect containers** — read-only output.

![Inspect containers — read-only output](docs/screenshots/containers-inspect.png)

**Start container** — review — not executed.

![Start container — review — not executed](docs/screenshots/container-legacy-start.png)

**Stop container** — review — not executed.

![Stop container — review — not executed](docs/screenshots/container-legacy-stop.png)

**Restart container** — review — not executed.

![Restart container — review — not executed](docs/screenshots/container-legacy-restart.png)

**Remove container** — review — not executed.

![Remove container — review — not executed](docs/screenshots/container-legacy-remove.png)

**Logs** — read-only output.

![Logs — read-only output](docs/screenshots/container-logs.png)

**Stats** — read-only output.

![Stats — read-only output](docs/screenshots/container-stats.png)

**Pause** — review — not executed.

![Pause — review — not executed](docs/screenshots/container-pause.png)

**Unpause** — review — not executed.

![Unpause — review — not executed](docs/screenshots/container-unpause.png)

**Rename** — form.

![Rename — form](docs/screenshots/container-rename.png)

**Exec / Shell** — form.

![Exec / Shell — form](docs/screenshots/container-exec.png)

</details>

<details>
<summary>Compose — 24 captures</summary>

**Attach existing local directory** — form.

![Attach existing local directory — form](docs/screenshots/compose-local-attach.png)

**Approve explicit local source association** — review.

![Approve explicit local source association — review](docs/screenshots/compose-attach-review.png)

**Attach local files to the selected discovered project** — form.

![Attach local files to the selected discovered project — form](docs/screenshots/compose-source-attach.png)

**Approve selected-project source association** — review.

![Approve selected-project source association — review](docs/screenshots/compose-source-attach-review.png)

**Compose action menu** — menu.

![Compose action menu — menu](docs/screenshots/compose-actions.png)

**Inspect compose** — read-only output.

![Inspect compose — read-only output](docs/screenshots/compose-inspect.png)

**Create Compose** — form.

![Create Compose — form](docs/screenshots/compose-create.png)

**Preview / Edit source** — source picker.

![Preview / Edit source — source picker](docs/screenshots/compose-source.png)

**Unregister** — review — not executed.

![Unregister — review — not executed](docs/screenshots/compose-unregister.png)

**Up (detached)** — review — not executed.

![Up (detached) — review — not executed](docs/screenshots/compose-up.png)

**Down** — review — not executed.

![Down — review — not executed](docs/screenshots/compose-down.png)

**Start project** — review — not executed.

![Start project — review — not executed](docs/screenshots/compose-start.png)

**Stop project** — review — not executed.

![Stop project — review — not executed](docs/screenshots/compose-stop.png)

**Restart project** — review — not executed.

![Restart project — review — not executed](docs/screenshots/compose-restart.png)

**Pull services** — review — not executed.

![Pull services — review — not executed](docs/screenshots/compose-pull.png)

**Build services** — review — not executed.

![Build services — review — not executed](docs/screenshots/compose-build.png)

**Services / Ps** — read-only output.

![Services / Ps — read-only output](docs/screenshots/compose-ps.png)

**Project logs** — read-only output.

![Project logs — read-only output](docs/screenshots/compose-logs.png)

**Exec service** — form.

![Exec service — form](docs/screenshots/compose-exec.png)

**Raw Compose preview with syntax colors** — read-only source.

![Raw Compose preview with syntax colors — read-only source](docs/screenshots/compose-preview.png)

**Compose editor and explicit Save** — unsaved editor.

![Compose editor and explicit Save — unsaved editor](docs/screenshots/compose-editor.png)

**Unsaved changes: default keep-editing choice** — discard confirmation.

![Unsaved changes: default keep-editing choice — discard confirmation](docs/screenshots/compose-discard.png)

**Approve a new Compose draft** — review.

![Approve a new Compose draft — review](docs/screenshots/compose-create-review.png)

**Create opens the syntax-highlighted draft directly** — draft — nothing written.

![Create opens the syntax-highlighted draft directly — draft — nothing written](docs/screenshots/compose-draft.png)

</details>

<details>
<summary>Images — 8 captures</summary>

**Images action menu** — menu.

![Images action menu — menu](docs/screenshots/images-actions.png)

**Inspect images** — read-only output.

![Inspect images — read-only output](docs/screenshots/images-inspect.png)

**Remove image** — review — not executed.

![Remove image — review — not executed](docs/screenshots/image-remove.png)

**Pull image** — form.

![Pull image — form](docs/screenshots/image-pull.png)

**Push reference** — review — not executed.

![Push reference — review — not executed](docs/screenshots/image-push.png)

**Build image** — form.

![Build image — form](docs/screenshots/image-build.png)

**Tag reference** — form.

![Tag reference — form](docs/screenshots/image-tag.png)

**History** — read-only output.

![History — read-only output](docs/screenshots/image-history.png)

</details>

<details>
<summary>Volumes — 4 captures</summary>

**Volumes action menu** — menu.

![Volumes action menu — menu](docs/screenshots/volumes-actions.png)

**Inspect volumes** — read-only output.

![Inspect volumes — read-only output](docs/screenshots/volumes-inspect.png)

**Remove volume** — review — not executed.

![Remove volume — review — not executed](docs/screenshots/volume-remove.png)

**Create volume** — form.

![Create volume — form](docs/screenshots/volume-create.png)

</details>

<details>
<summary>Networks — 6 captures</summary>

**Networks action menu** — menu.

![Networks action menu — menu](docs/screenshots/networks-actions.png)

**Inspect networks** — read-only output.

![Inspect networks — read-only output](docs/screenshots/networks-inspect.png)

**Remove network** — review — not executed.

![Remove network — review — not executed](docs/screenshots/network-remove.png)

**Create network** — form.

![Create network — form](docs/screenshots/network-create.png)

**Connect container** — form.

![Connect container — form](docs/screenshots/network-connect.png)

**Disconnect container** — form.

![Disconnect container — form](docs/screenshots/network-disconnect.png)

</details>

<details>
<summary>Search, Help, Disk Usage and compact layout — 5 captures</summary>

**Search focus and caret navigation** — search input.

![Search focus and caret navigation — search input](docs/screenshots/search-input.png)

**Grouped keyboard help** — read-only help.

![Grouped keyboard help — read-only help](docs/screenshots/help.png)

**Scrollable help and scrollbar position** — read-only help.

![Scrollable help and scrollbar position — read-only help](docs/screenshots/help-scroll.png)

**Read-only Docker Disk Usage** — read-only output.

![Read-only Docker Disk Usage — read-only output](docs/screenshots/disk-usage.png)

**Compact 76×22 layout** — dashboard.

![Compact 76×22 layout — dashboard](docs/screenshots/responsive.png)

</details>

## Workflows

| Section | Operations |
| --- | --- |
| Containers | List/filter/inspect existing containers; start/stop/restart, pause/unpause, rename, interactive Exec/Shell, opt-in logs/stats, non-force removal. **No Create/Run-new container flow.** |
| Compose | Discover existing projects; Up/Down, start/stop/restart, pull/build, Ps/logs, interactive service Exec, explicit local-source association, Unregister, source preview/edit. |
| Images | Inspect, pull/push, local build, tag, history, exact-reference removal. |
| Volumes | Inspect, create with explicit driver/options, remove. |
| Networks | Inspect, create, connect/disconnect containers, remove; built-in networks are protected. |

Click **Actions** for the selected section's operations. Image Pull/Build and volume/network Create need no selected row. Registry operations reuse Docker authentication; dockdock does not implement login. **Disk Usage**, below Help in the sidebar or browse-only `g`, opens a read-only `docker system df` summary with Refresh, scrolling and Close; it never prunes. Docker's sizes/reclaimable values are not a host-capacity estimate.

Container lifecycle, health and ports are separate: running does not mean healthy. Health includes healthy/unhealthy/starting/no-healthcheck/unknown; ports retain host IP, port and protocol, with exposed-only distinguished from unavailable metadata. Image usage matches exact full image IDs across all containers, including stopped containers; incomplete collection means **Unknown**, never Unused. These non-atomic observations are not removal guarantees. Refresh/reopen details to update snapshots.

## Compose source: read, edit, save, apply separately

For an existing discovered project, click **Source**, choose Preview/Edit in Actions, or press `e`. Opening the picker shows ordered file paths, not raw contents. Explicit **Preview** opts into bounded raw text, which can contain secrets. Remote daemon paths may not exist locally: the picker reports unavailable source instead of inventing content. **Attach existing** lets you approve an existing absolute local directory and an ordered JSON filename array such as `["compose.yaml","override.yaml"]`; it creates no Docker project and never runs Up.

Preview → **Edit** opens a multiline UTF-8 editor with display-only best-effort YAML/JSON syntax coloring. No `.env` is read, variables are not expanded, and highlighting is not Compose schema validation. Paste, arrows, Home/End, Ctrl+Home/End and whole-grapheme deletion support Unicode and CRLF. Tab/Shift+Tab moves focus among text, Save and Cancel; visible focus and line/column identify the active control.

**Save is explicit**: click Save, focus Save and Enter, or press Ctrl+S. Saving does not run Up, restart or rebuild. Esc/Cancel requests close; dirty text asks whether to discard, defaulting to keeping edits. Source Ctrl+C also requests guarded close. Apply lifecycle changes separately after reviewing their confirmation.

### Source safety and local metadata

- Existing source files must be local regular non-symlink UTF-8 files, at most **256 KiB**. Symlinked/unavailable paths need a materialized local copy. Save validates one YAML mapping document, not Compose semantics.
- Reads/saves authorize the captured project, pinned endpoint, directory and **ordered file list** against fresh discovery or an explicit private binding. Merely displaying a daemon-label path does not authorize reading it.
- Save preserves Unix permission bits, uses a private same-directory temporary file and atomic replacement, and rechecks fingerprint, file identity and source binding. Conflicts keep dirty text; no-op Save preserves the inode. This is not hostile-writer compare-and-swap. Ownership, ACLs and xattrs are not migrated; avoid concurrent replacement of source files/directories.
- Explicit associations store only approved name/endpoint/path metadata, not YAML, `.env`, buffers or operation inputs. The file is `dockdock/projects.json` under `$XDG_CONFIG_HOME` or the OS user-config directory. Startup lookup is read-only; approved associations remain after Down. Private Unix `0600` validation is retained; Windows ACL/native persistence is unverified.

## Compose Attach/Create

Two separate Compose actions are available; neither starts Docker resources:

- **Attach directory** / browse-only `A`: approve a project name, an existing absolute local directory and ordered existing Compose files, without needing a running/discovered project. Store only the private binding; never run Up automatically. This is distinct from attaching replacement local files to an already selected discovered project.
- **Create Compose** / browse-only `n`: review a project name and a **new, nonexistent directory** beneath an existing trusted parent; approval opens the syntax-highlighted multiline editor directly. No directory/file is written until explicit **Save**. Save creates the approved local directory and `compose.yaml`, plus private binding metadata; cancel/discard before Save leaves nothing. Review partial-save errors rather than assuming rollback. No Up, pull or build follows Save.

### Absolute directory input examples

Enter or paste the **literal full local path**, without shell quotes. The directory inputs do not expand `~`, `$HOME`, environment variables or shell expressions. Spaces are accepted as part of the path; for example `/home/alex/projects/demo stack`. Examples are hints only, never prefilled values or instructions to create a directory.

| Local OS | Absolute directory example |
| --- | --- |
| Linux | `/home/alex/projects/demo-stack` |
| macOS | `/Users/alex/projects/demo-stack` |
| Windows | `C:\Users\alex\projects\demo-stack` |

For **Attach directory** and selected-project **Source → Attach existing**, the directory and selected Compose files must already exist locally; symlink parents are rejected. For **Create Compose**, the parent must already exist and the target directory must not exist. Nothing is created from a hint or from Review; the approved draft requires explicit editor Save. These are native-OS path examples, not a claim of native macOS/Windows runtime verification.

### Unregister is not Down

Select a registered Compose row, then click **Unregister** (toolbar or Actions), press browse-only `d`, or press Delete. Review the captured project/directory and choose **OK / Cancel**, default Cancel. **Unregister removes only that exact private registration for the selected endpoint**. It does not delete Compose files, directories, containers, networks, images or volumes, and never invokes Docker Up/Down or removal commands. Other registrations are preserved; an empty private registry is retained.

Broken registrations can be unregistered even if their directory/files are missing or their YAML is invalid. Running projects can also be unregistered: Docker discovery may keep the row visible, now **discovered**, without an explicit private association. A discovered-only project has no private registration to remove; dockdock explains this instead of inventing one. A changed endpoint, binding or registry requires a fresh review.

**Down** is separate: it stops/removes the project's Docker containers/networks while preserving volumes, images, orphans and the private registration. Containers remain existing-only with no Create/Run-new action. New Compose drafts do not write files until Save, and source operations never imply Up.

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

No global prune, force removal or container volume deletion is requested. Running/unknown-state container removal is refused. Image deletion rechecks the exact displayed tag's full image ID. Compose Down preserves volumes, images, orphans and explicit source associations (`down --timeout 10`, no `--volumes`). Captured confirmations survive refresh and resist stale/double submission. Bounded, cancellable operations do not guarantee daemon-side rollback after timeout: refresh before retrying.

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
go build -trimpath -o bin/dockdock-next ./cmd/dockdock
```

Unit tests use injected backends/subprocesses and disposable files; no Docker daemon is required. CLI orchestration lives in `internal/app`, Docker operations and guarded source I/O in `internal/docker`, interaction/rendering in `internal/tui`; shared leaves are `internal/safetext` and `internal/buildinfo`. See `internal/README.md` for the architecture.

Actions runs on main pushes, pull requests and manual dispatch. Hosted checks cover formatting, tests/race/vet on Linux/macOS, secret and vulnerability scanning, six-target cross-builds and temporary-destination installer checks. Native Windows coverage is **build/install smoke only**, not a passing application security suite or Docker/TUI validation. CI does not publish, tag, upload releases or require project secrets; releases are published separately. See [CONTRIBUTING.md](CONTRIBUTING.md) for gates and [INSTALL.md](INSTALL.md) for packaging.
