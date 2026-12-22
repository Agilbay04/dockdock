# SSH Compose screenshots — dockdock v1.5.0

These are color renders of an actual Linux dockdock PTY session with neutral Docker and SSH fixtures, not screenshots from a live server. [Capture metadata and hashes](captures.json) · [Historical v1.4.0 gallery](../README.md).

### Attach review

The named SSH endpoint, server directory and ordered files are visible before approval. Cancel is selected by default. Attach registers metadata only.

![SSH Attach review](01-attach-review.png)

### Registered project after restart

The registration for `demo-site` is visible after restarting dockdock, even before the fixture reports any running containers for the project.

![Registered SSH Compose project](02-registered-project.png)

### Ps after approval

Approved `Ps` shows the fixture's running `web` service and its status without displaying raw container command arguments.

![Remote Compose Ps output](03-ps-approved.png)

### Down review, canceled

The dialog shows the server, files, and volume/image preservation notice. Cancel was accepted without dispatching `Down`.

![Remote Compose Down review with Cancel focused](04-down-review.png)
