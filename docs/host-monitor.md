# Header host monitor (v1.3.0)

The dashboard header pairs a compact, three-line ASCII outline of dockdock's whale with its name/version. The full installation/about artwork is unchanged. CPU and RAM use simple Unicode symbols plus explicit text labels, without requiring a Nerd Font.

## What is measured

The monitor samples the **whole selected Linux host**, not a sum of container usage:

- CPU is the change between two aggregate `/proc/stat` samples, shown as 0–100% across the host. Idle includes I/O wait; guest counters are not counted twice. The first sample cannot establish a CPU percentage and displays `—` until another valid sample arrives.
- RAM is used/total memory from `/proc/meminfo`, displayed in GiB: used is `MemTotal - MemAvailable`. It is not merely `MemTotal - MemFree`.

Local Linux Unix-socket connections read the client host's proc filesystem. A local Unix socket is not proof that the daemon is on the same host: Docker Desktop, socket proxies and containers forwarding a socket may represent a different machine. Do not interpret local-host measurements as Docker VM measurements. Unsupported platforms/transports show unavailable values, never laptop measurements substituted for a remote server.

SSH connections sample the selected SSH host with a fixed, read-only command for `/proc/stat` and `/proc/meminfo`. No sudo, agent installation, Python dependency, password storage or SSH-config modification is needed. Existing OpenSSH authentication, host verification and connection reuse still apply. A non-Linux SSH server may not provide these proc files and will show `—`.

## Refresh and failures

Metrics are sampled independently from resource lists, with one request in flight and a bounded timeout. The normal monitor cadence is five seconds; errors use bounded backoff up to one minute rather than rapid retries. An unsupported local platform/transport stops automatic sampling until an endpoint switch. Resource `--refresh-interval 0` disables resource polling, not the independent header monitor.

The remote request has a three-second context budget plus bounded process-pipe cleanup (up to 200ms). Captured stdout is capped at 64KiB and stderr has a separate cap. For local proc reads, cancellation releases the caller but cannot forcibly interrupt a permanently blocked OS open/read/close on a pathological proc mount; it is not a leak-free cancellation guarantee.

Endpoint changes cancel old work, clear CPU history and reject late samples from the previous endpoint. Invalid, missing or failed samples show `—`, not zero or stale numbers presented as live. Sampling never blocks resource-list publication or changes Docker resources.

Like normal resource refresh, monitor updates must not introduce bright refreshing badges or clear/redraw the whole layout. Identical displayed values yield identical header content. Narrow layouts retain text labels and truncate optional endpoint text rather than overlapping the logo/version and metrics.

## Verification limits

Unit/race tests and isolated Docker/SSH fixtures cover parsing, CPU deltas, cancellation, endpoint isolation, layout, pending/error states and sampling counts. Synthetic fixture numbers are not real host measurements. Real laptop-to-server monitoring and native non-Linux runtime behavior require separate verification.
