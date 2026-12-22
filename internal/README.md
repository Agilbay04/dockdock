# Internal packages

```text
cmd/dockdock
    └── app                 CLI flags, exit codes, snapshots, terminal startup
        ├── tui             Bubble Tea model/update, views, mouse/focus/input,
        │   │               source editor state, highlighting and rendering
        │   └── docker      Backend contracts/data and Docker implementation
        └── docker          Read-only CLI modes and backend construction

app, tui ──> buildinfo       One application version, also read by release.py
app, tui, docker ──> safetext Terminal-control sanitization (no I/O)
```

Imports only follow the arrows. `docker` never imports `app`, `tui`, Bubble Tea
or Lip Gloss; `tui` never imports `app`. `architecture/packages_test.go` guards
these ownership rules, and the Go compiler rejects import cycles.

## Responsibilities

- **`app`** is thin application/CLI orchestration. `RunCLI`, `OpenDocker`,
  `DockerFactory`, `Snapshot` and `Version` remain its CLI-facing entrypoints.
  It parses arguments, chooses a read-only mode or starts the terminal program,
  translates errors to exit codes, and closes the model on exit. It does not
  implement Docker execution, source-file persistence or terminal rendering.
- **`docker`** owns endpoint resolution/pinning, bounded and cancellable process
  execution, resource/metadata/disk-usage queries, operation preparation and
  identity revalidation, Compose discovery/lifecycle, the private source-path
  registry, and guarded raw Compose-file Read/Save. Backend data such as
  `Resource`, `ComposeProject`, `Draft`, `Operation` and `ComposeDocument` live
  here because both CLI and TUI consume the same backend values. No extra
  domain framework or mirrored type aliases are needed. Operation seals,
  source fingerprints and file identity remain private to the backend.
- **`tui`** owns interaction state and rendering only: asynchronous model
  messages, captured targets, search/forms, confirmations, source editor,
  grapheme-safe input, the canvas, cached syntax colors, and pane scrollbars.
  It invokes backend contracts, not a host shell. Interactive Exec still uses
  Bubble Tea's terminal handoff with the backend-prepared Docker command.
- **`safetext`** contains shared terminal-safe string transformations, without
  Docker or UI dependencies. **`buildinfo`** contains the shared `1.5.0` version.

Tests live alongside the package whose behavior they exercise. Mixed historical
files were split by test responsibility; existing assertions were retained.
Small package-local test fixtures use temporary files or injected executors,
not real Docker mutations, user Compose files or environment files.

## Docker communication and Down policy

Engine resource queries, lifecycle actions, exec, stats/logs, image transfers,
and BuildKit builds run through the **official Docker Go SDK** (`moby/client`
and `moby/buildkit`) over endpoint-pinned transports. Compose orchestration,
context resolution/management, and remote Compose file access continue to use
the Docker CLI / OpenSSH. There is no dockdock background daemon/service;
CLI/SSH commands use argv arrays, bounded output and cancellation, never a
local host shell.

Compose **Down is unchanged**: `down --timeout 10`, without `-v`/`--volumes`,
image removal or orphan removal. It preserves volumes and explicit local-source
associations. This refactor adds no volume-deleting action. Source Preview,
Edit and explicit Save remain separate from Up/Down and never apply changes.

## Compose attachment and local creation

Containers remain existing-only. Compose additionally supports **Attach directory**
(`A`) and **Create Compose** (`n`) in Actions and as mouse controls. This policy
supersedes the earlier Compose existing-only restriction; selected-project
Source → Attach existing remains a separate fixed-target association workflow.

- Attach directory accepts a name, existing clean absolute directory and 1–16
  ordered regular files (default `["compose.yaml"]`). For local connections it
  retains local Attach behavior. For a supported named SSH context the same
  control requires literal POSIX paths confined to the reviewed server directory.
  The pinned, bounded helper proves regular non-symlink files without reading
  their contents or writing to the server. Review names the SSH target and
  defaults to Cancel. Approval repeats the proof and fresh duplicate discovery,
  then publishes only endpoint, path and source-scope metadata. Host-only SSH
  and unsupported endpoints never fall back to local Attach.
- Registry rows survive refresh/restart without Docker resources. Legacy entries
  without a source scope remain client-local. Scope and ordered paths participate
  in exact binding checks; server entries use Remote Compose/Source, and
  Unregister removes only their private metadata. A persistent advisory lock
  serializes cooperating registry writers; discovery and server-file proof are
  point-in-time checks, not an atomic transaction with the server or daemon.
- Create Compose accepts a name and a new clean absolute directory whose parent
  already exists. Review displays the exact directory/file scope and defaults to
  Cancel. Approval opens the syntax-colored editor immediately with the safe
  in-memory draft `services: {}`. It creates **nothing** until explicit Save.
- The new-file editor carries a backend-private approved Create capability rather
  than claiming live daemon discovery. Save rechecks its sealed operation,
  endpoint, parent inode, name availability, absent directory and registry state;
  creates only one directory (0700) and `compose.yaml` (0600) exclusively; validates
  bounded UTF-8 YAML; and publishes the explicit private source binding. Successful
  readback transitions to the ordinary guarded existing-file editor.
- Discard before first Save leaves no directory, file or registry record. On
  pre-publication failure, cleanup removes only the exact owned file inode and
  empty owned directory, never recursively. Moved/replaced directories and uncertain
  post-publication failures are reported as partial outcomes, not false rollback.
  Multiple filesystem objects and registry persistence are not crash-atomic;
  same-user hostile concurrent filesystem changes are outside a transactional
  filesystem guarantee. No contents, environment values or secrets enter metadata.

Engine resource operations use the official Docker Go SDK; Compose and
context workflows remain CLI/OpenSSH-based. Local Attach/Create/Save never runs
Up, pull, build or another Docker mutation. All Go workflow tests use isolated
temporary filesystem fixtures and injected read-only Docker executors or mock
SDK transports.
