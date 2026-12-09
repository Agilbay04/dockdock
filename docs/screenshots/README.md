# Screenshot index — dockdock v1.0.0

[Back to the README gallery](../../README.md#screenshots).

64 screenshots from an actual PTY session, rendered from terminal cells with their captured colors. The gallery covers all 36 entries across the five Actions menus, plus dashboards, inspect panes, source association, syntax-colored preview/edit, unsaved/draft confirmation states, search, scrollable help, Disk Usage and the 76×22 layout.

Local paths are visibly redacted. Only disposable demo resource names and demo source/log contents are shown. Sidebar counts and Disk Usage are host-wide observations, not fixture-only totals. A screenshot documents its labeled UI stage, not every possible success/error outcome or platform. Mutation forms/reviews are not execution results; Exec forms are not active-shell captures; displayed editor changes and new drafts were not saved. The screenshots do not expand the platform verification claims in the main README.

## Actions-menu coverage

Every implemented menu entry has a dedicated capture. Inspect is captured separately for each resource section.

| Section | Action | Captured stage |
| --- | --- | --- |
| Containers | [Start container](container-legacy-start.png) | review — not executed |
| Containers | [Stop container](container-legacy-stop.png) | review — not executed |
| Containers | [Restart container](container-legacy-restart.png) | review — not executed |
| Containers | [Remove container](container-legacy-remove.png) | review — not executed |
| Containers | [Logs](container-logs.png) | read-only output |
| Containers | [Stats](container-stats.png) | read-only output |
| Containers | [Pause](container-pause.png) | review — not executed |
| Containers | [Unpause](container-unpause.png) | review — not executed |
| Containers | [Rename](container-rename.png) | form |
| Containers | [Exec / Shell](container-exec.png) | form |
| Compose | [Attach directory](compose-local-attach.png) | form |
| Compose | [Create Compose](compose-create.png) | form |
| Compose | [Preview / Edit source](compose-source.png) | source picker |
| Compose | [Unregister](compose-unregister.png) | review — not executed |
| Compose | [Up (detached)](compose-up.png) | review — not executed |
| Compose | [Down](compose-down.png) | review — not executed |
| Compose | [Start project](compose-start.png) | review — not executed |
| Compose | [Stop project](compose-stop.png) | review — not executed |
| Compose | [Restart project](compose-restart.png) | review — not executed |
| Compose | [Pull services](compose-pull.png) | review — not executed |
| Compose | [Build services](compose-build.png) | review — not executed |
| Compose | [Services / Ps](compose-ps.png) | read-only output |
| Compose | [Project logs](compose-logs.png) | read-only output |
| Compose | [Exec service](compose-exec.png) | form |
| Images | [Remove image](image-remove.png) | review — not executed |
| Images | [Pull image](image-pull.png) | form |
| Images | [Push reference](image-push.png) | review — not executed |
| Images | [Build image](image-build.png) | form |
| Images | [Tag reference](image-tag.png) | form |
| Images | [History](image-history.png) | read-only output |
| Volumes | [Remove volume](volume-remove.png) | review — not executed |
| Volumes | [Create volume](volume-create.png) | form |
| Networks | [Remove network](network-remove.png) | review — not executed |
| Networks | [Create network](network-create.png) | form |
| Networks | [Connect container](network-connect.png) | form |
| Networks | [Disconnect container](network-disconnect.png) | form |

## Complete capture index

### Overview (5)

- [Containers dashboard](containers.png) — dashboard.
- [Compose dashboard](compose.png) — dashboard. Local path redacted.
- [Images dashboard](images.png) — dashboard.
- [Volumes dashboard](volumes.png) — dashboard.
- [Networks dashboard](networks.png) — dashboard.

### Containers (12)

- [Containers action menu](containers-actions.png) — menu.
- [Inspect containers](containers-inspect.png) — read-only output.
- [Start container](container-legacy-start.png) — review — not executed.
- [Stop container](container-legacy-stop.png) — review — not executed.
- [Restart container](container-legacy-restart.png) — review — not executed.
- [Remove container](container-legacy-remove.png) — review — not executed.
- [Logs](container-logs.png) — read-only output.
- [Stats](container-stats.png) — read-only output.
- [Pause](container-pause.png) — review — not executed.
- [Unpause](container-unpause.png) — review — not executed.
- [Rename](container-rename.png) — form.
- [Exec / Shell](container-exec.png) — form.

### Compose (24)

- [Attach existing local directory](compose-local-attach.png) — form. Local path redacted.
- [Approve explicit local source association](compose-attach-review.png) — review. Local path redacted.
- [Attach local files to the selected discovered project](compose-source-attach.png) — form. Local path redacted.
- [Approve selected-project source association](compose-source-attach-review.png) — review. Local path redacted.
- [Compose action menu](compose-actions.png) — menu. Local path redacted.
- [Inspect compose](compose-inspect.png) — read-only output. Local path redacted.
- [Create Compose](compose-create.png) — form. Local path redacted.
- [Preview / Edit source](compose-source.png) — source picker. Local path redacted.
- [Unregister](compose-unregister.png) — review — not executed. Local path redacted.
- [Up (detached)](compose-up.png) — review — not executed. Local path redacted.
- [Down](compose-down.png) — review — not executed. Local path redacted.
- [Start project](compose-start.png) — review — not executed. Local path redacted.
- [Stop project](compose-stop.png) — review — not executed. Local path redacted.
- [Restart project](compose-restart.png) — review — not executed. Local path redacted.
- [Pull services](compose-pull.png) — review — not executed. Local path redacted.
- [Build services](compose-build.png) — review — not executed. Local path redacted.
- [Services / Ps](compose-ps.png) — read-only output. Local path redacted.
- [Project logs](compose-logs.png) — read-only output. Local path redacted.
- [Exec service](compose-exec.png) — form. Local path redacted.
- [Raw Compose preview with syntax colors](compose-preview.png) — read-only source. Local path redacted.
- [Compose editor and explicit Save](compose-editor.png) — unsaved editor. Local path redacted.
- [Unsaved changes: default keep-editing choice](compose-discard.png) — discard confirmation. Local path redacted.
- [Approve a new Compose draft](compose-create-review.png) — review. Local path redacted.
- [Create opens the syntax-highlighted draft directly](compose-draft.png) — draft — nothing written. Local path redacted.

### Images (8)

- [Images action menu](images-actions.png) — menu.
- [Inspect images](images-inspect.png) — read-only output.
- [Remove image](image-remove.png) — review — not executed.
- [Pull image](image-pull.png) — form.
- [Push reference](image-push.png) — review — not executed.
- [Build image](image-build.png) — form.
- [Tag reference](image-tag.png) — form.
- [History](image-history.png) — read-only output.

### Volumes (4)

- [Volumes action menu](volumes-actions.png) — menu.
- [Inspect volumes](volumes-inspect.png) — read-only output.
- [Remove volume](volume-remove.png) — review — not executed.
- [Create volume](volume-create.png) — form.

### Networks (6)

- [Networks action menu](networks-actions.png) — menu.
- [Inspect networks](networks-inspect.png) — read-only output.
- [Remove network](network-remove.png) — review — not executed.
- [Create network](network-create.png) — form.
- [Connect container](network-connect.png) — form.
- [Disconnect container](network-disconnect.png) — form.

### Navigation (5)

- [Search focus and caret navigation](search-input.png) — search input.
- [Grouped keyboard help](help.png) — read-only help.
- [Scrollable help and scrollbar position](help-scroll.png) — read-only help.
- [Read-only Docker Disk Usage](disk-usage.png) — read-only output.
- [Compact 76×22 layout](responsive.png) — dashboard.

## Capture integrity

[captures.json](captures.json) lists the 64 image filenames, stages, redaction flags and SHA-256 values. It contains no private paths, raw terminal buffers or source contents. The binary digest identifies the Linux/amd64 artifact used for this capture, not the archive checksum or a cross-platform runtime claim.
