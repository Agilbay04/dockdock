# Key-feature gallery

Six user-provided screenshots showing **dockdock v1.3.0** connected to the SSH
server alias `my-server`. These replace the previous locally generated PTY
captures and add the remote Compose editor. The images are converted from the
supplied JPEGs to PNG without resizing; they are not new agent-generated captures.

SSH endpoint values and the personal remote source path are covered with opaque
redactions. The Compose example contains an environment-variable reference for
its API key, not a resolved credential. Other displayed resources and image
references are retained from the supplied screenshots. Resource counts and host
CPU/RAM values belong to the captured server session.

The editor is explicitly **UNSAVED** and shows **Save only; no Up/restart/build**.
Neither that image nor the Actions menu is evidence of a completed save or
lifecycle operation. The visible version is v1.3.0; the capture binary's hash was
not independently measured, so the previous PTY payload hash is not attributed
to these screenshots.

- [Containers](containers.png): SSH dashboard, host CPU/RAM and selected stopped Garage UI container.
- [Connections](connections.png): Local/default and saved SSH connection, with endpoint values redacted.
- [Compose editor](compose-editor.png): unsaved remote Docling source buffer, with source path redacted.
- [Actions](actions.png): contextual menu for stopped Garage UI, including available and disabled actions.
- [Images](images.png): image sizes and usage, including Mailpit used by an exited container.
- [Inspect](inspect.png): Garage UI identity, exited state, exit code, health and exposed port.

[Image hashes and capture provenance](captures.json) · [Project README](../../README.md)
