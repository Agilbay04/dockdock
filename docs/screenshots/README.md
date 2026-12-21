# Key-feature gallery

Seven **dockdock v1.4.0** screenshots captured from native **GNOME Terminal**
windows connected to the Local/default Docker engine. They show actual terminal
pixels, not HTML mockups or reconstructed screens. Two capture sessions are
represented:

- The five resource views show the owner's existing Docker data. Only read-only
  views and the Actions menu were opened. Resource counts, sizes and host CPU/RAM
  are observations at that time, not benchmarks.
- The Compose preview and editor show an **isolated neutral sample file**,
  attached through isolated application configuration. The editor screenshot
  contains an unsaved change that was discarded. The private scratch source
  path is covered by an opaque redaction in each image; the rest of the pixels
  are unchanged.

No lifecycle, build, pull/push, or prune operation was submitted in either
session. Container identity, state, start/finish times and restart counts were
compared before and after each session and remained unchanged. No user Compose
source, logs, environment values, credentials or private endpoints were
captured. Screenshot details and per-image hashes are recorded in the manifest.

- [Containers](containers.png): existing containers, with the running, healthy ceki-ceki container selected.
- [Disk Usage](disk-usage.png): Docker-reported resource sizes and reclaimable space; the prune button is visible but was not invoked.
- [Compose preview](compose-preview.png): read-only preview of a neutral sample file.
- [Compose editor](compose-edit.png): the same sample with an unsaved change; no Save or deployment was performed.
- [Actions](actions.png): enabled and disabled actions for the running ceki-ceki container; not evidence of executing an operation.
- [Images](images.png): tagged image rows, with Mailpit selected and used by its existing exited container.
- [Inspect](inspect.png): read-only ceki-ceki identity, public image reference, running/healthy state and loopback port.

[Image hashes and capture provenance](captures.json) · [Project README](../../README.md)
