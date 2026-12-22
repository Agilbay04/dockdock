# SSH Compose screenshots — dockdock v1.5.0

Captured from an actual GNOME Terminal window using an existing named SSH Docker context. Private paths are covered by opaque masks. No project was registered and the four remote containers' lifecycle records were unchanged. [Capture metadata and hashes](captures.json) · [Local dashboard gallery](../README.md).

### Attach directory form

The form asks for an existing server directory and an ordered Compose file list. The project and directory fields were left blank; the form was not submitted.

![SSH Attach directory form before submission](01-attach-form.png)

### Existing project discovered over SSH

The dashboard discovers the existing project and shows four exited containers. The project was not registered with Attach.

![Existing SSH Compose project shown as discovered](02-discovered-project.png)

### Ps after approval

Read-only `Ps` ran on the server and displays four exited services. No local Compose files were used.

![Remote Compose Ps output](03-ps-approved.png)

### Down review, canceled

The dialog identifies the selected server and explains that volumes and images would be kept. Cancel was accepted without running `Down`.

![Remote Compose Down review with Cancel focused](04-down-review.png)
