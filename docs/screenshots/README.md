# Key-feature gallery

Five **dockdock v1.4.0** screenshots captured directly from a native **GNOME
Terminal** window connected to the owner's current **Local/default** Docker
engine. These are real terminal-window pixels, not a PTY re-render, HTML mockup,
or invented/test-fixture data. The previous v1.3.0 SSH screenshots are replaced.

Only read-only views and the contextual Actions menu were opened. No lifecycle,
source-write, build, pull/push, or prune operation was submitted. All 20 existing
container identities, states, start/finish times and restart counters were
compared before and after and remained unchanged. Application configuration was
isolated, and the temporary terminal session was closed after capture.

Resource counts, sizes and host CPU/RAM are observations at capture time; they
are not fixture-only totals or cross-platform benchmark results. Tagged image
rows and unique image counts can differ. No logs, environment values, source
files, credentials, private endpoints or personal paths were captured. No
redactions or rescaling were necessary; metadata was removed without altering
any decoded pixels.

- [Containers](containers.png): 20 existing containers loaded, with the running, healthy ceki-ceki container selected.
- [Disk Usage](disk-usage.png): Docker-reported resource sizes and reclaimable space; the prune button is shown but was not invoked.
- [Actions](actions.png): enabled and disabled actions for the running ceki-ceki container; not evidence of executing an operation.
- [Images](images.png): 29 tagged image rows loaded, with Mailpit selected and used by its existing exited container.
- [Inspect](inspect.png): read-only ceki-ceki identity, public image reference, running/healthy state and loopback port.

[Image hashes and measured capture provenance](captures.json) · [Project README](../../README.md)
