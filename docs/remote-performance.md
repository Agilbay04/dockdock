# Refresh and remote performance (v1.3.0)

These controls are included in v1.3.0.
The transport remains dockdock → Docker CLI → the pinned Docker endpoint; no Docker SDK migration is included.

## Refresh policy

Only the active section is polled. Default polling uses 3 seconds for local endpoints and 10 seconds for SSH endpoints. The interval is completion-relative, so a slow load is not immediately followed by the next periodic request. Dialogs, busy operations and open data panes defer background list polling.

Override polling when launching dockdock:

```sh
dockdock --refresh-interval 15s
dockdock --refresh-interval 0
```

`0` disables periodic polling. Positive intervals must be at least one second. The setting does not disable initial loading, explicit Refresh, or the authoritative refresh after an operation. It applies to the TUI, not the one-shot `--snapshot` command.

Recently loaded sections keep their rows when revisited and avoid a redundant fetch while fresh. Manual Refresh is still available. Unknown/not-yet-loaded sections must not be mistaken for confirmed empty sections.

Repeated errors increase the completion-relative retry delay exponentially, up to one minute (or the configured interval if it is longer). Successful loading resets backoff; explicit Refresh bypasses the delay. Only one pending poll timer is retained. Manual-only mode schedules no automatic error retries.

**Calm rendering:** background reads are silent — the bright top-right badge is reserved for `CONNECTED` (connect event), `WORKING` (mutation in progress) and `UNAVAILABLE` (list error). Manual refresh shows a quiet `refreshing…` note in the bottom status area. When refreshed data is unchanged, the rendered view is byte-identical: no badge blink, no value flicker.

Displayed values never degrade during a refresh: existing rows keep their health/ports/usage until fresh enrichment completes for the same resource identities. On enrichment errors, unknown fields render as quiet `—` placeholders plus the error note — stale metadata is never presented as current. First load holds publication briefly (~250ms); if metadata completes within the hold, users see the final rows directly. Only when metadata is genuinely slow do rows publish early with a `loading metadata…` subline and `Metadata: loading…` in the selected panel.

Successful source Save/Create and uncertain remote-operation outcomes (error, timeout or cancellation) invalidate read freshness and schedule reconciliation. Cancellation is not daemon rollback; tracked late completions can trigger another reconciliation without reopening a cancelled dialog.

## Progressive loading and shared reads

When enrichment exceeds the initial hold, Containers and Images publish base rows before metadata completes. Health, ports and image-consumer information remain pending/unknown until enrichment succeeds. Metadata failure does not establish that an image is unused.

Read-only container snapshots can be shared across Containers and Images for a bounded freshness period. The cache is scoped to the selected endpoint; switching endpoints and operations invalidate it. Compose discovery keeps its separate safe label projection.

Cached displays are not mutation authority. Before executing an operation, endpoint identity, captured resource identity/state and the existing operation/source guards still apply.

## SSH connection reuse

Optional client-side OpenSSH connection sharing can reduce repeated transport setup. Use the same SSH alias in dockdock as in your SSH configuration. A private `~/.ssh` directory is required for a socket path located there. For an existing host block, the usual OpenSSH options are:

```sshconfig
Host demo-server
    HostName server.example.test
    User ops
    ControlMaster auto
    ControlPath ~/.ssh/control-%C
    ControlPersist 5m
```

This example does not provision authentication, disable host-key checks, change fail2ban, or open the Docker TCP API. Prepare the existing key/agent and verify the host independently; password-only SSH is unsupported because requests never prompt. Use `ssh -G demo-server` to inspect effective settings and `ssh -O check demo-server` to check an existing master.

SSH reuse and application caching solve different costs. A successful first connection does not prove later daemon requests are fast, and a faster list does not prove a fail2ban issue is resolved.

## Verification limits

Phase diagnostics are currently private, opt-in, in-memory counters used by package tests and benchmarks (process/base-list/enrichment/snapshot timing and cache counters). They do not write a trace file, expose a user-facing performance dashboard, log raw commands or print into the TUI. There is no user-facing phase trace in v1.3.0.

Synthetic delayed-executor tests and actual PTY runs can demonstrate first-row visibility, request deduplication, polling behavior and stale-result safety without touching a user's daemon. Their timings are not real-network speedup claims. Real remote improvement must be checked on the same server, resource set and SSH settings before and after upgrading.
