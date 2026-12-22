# Local dashboard screenshots

The five v1.5.0 resource views were captured from an actual **GNOME Terminal** window with dockdock connected to the existing Local/default Docker engine. Only read-only views and the Actions menu were opened. All 20 container IDs, lifecycle states, start/finish timestamps and restart counts were unchanged before and after the session. Counts, sizes and host CPU/RAM reflect the capture session, not benchmarks.

- [Containers](containers.png): the running, healthy Redis container is selected.
- [Disk Usage](disk-usage.png): Docker/Buildx-reported sizes and reclaimable space; no prune was performed.
- [Actions](actions.png): available and unavailable actions for the running Redis container; no action was selected.
- [Images](images.png): tagged image rows with Mailpit selected and one exited container shown as a consumer.
- [Inspect](inspect.png): read-only Redis identity, image, running/healthy state and IPv4/IPv6 port bindings.

## Compose source views — v1.5.0

Both views show an existing local Compose project in GNOME Terminal. Private source details are redacted. No changes were made or saved.

- [Compose preview](compose-preview.png): read-only source preview.
- [Compose editor](compose-edit.png): the same source opened in the editor before any changes.

[Image hashes and provenance](captures.json) · [SSH Compose gallery](compose-ssh/README.md) · [Project README](../../README.md)
