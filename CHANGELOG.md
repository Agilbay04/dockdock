# Changelog

## 1.0.1 — Unreleased

### Fixed

- Preserve multiline Compose paste from terminals that send lone carriage returns. Existing CRLF pairs, indentation, Unicode, and literal backslash sequences are retained; paste still requires an explicit Save and never runs Compose Up.
- Improve resource-information readability in tables, Selected, Inspect, and Stats with kind-specific labels, individual port bindings, bounded consumer lists, and adaptive panel sizing.
- Preserve legitimate hexadecimal resource names and keep core fields/metadata warnings visible when Selected has limited vertical space.

### Changed

- Human-facing CLI and dashboard versions now include one `v` prefix: `dockdock v1.0.1`. Snapshot and manifest versions remain numeric: `1.0.1`.
- Newly built archives use `dockdock_v1.0.1_OS_ARCH.ext`. Automation that parses `--version` or constructs archive filenames must account for the new prefix.
- Offline installers recognize both legacy no-`v` and new single-`v` version output while retaining existing validation and replacement guards.

### Distribution status

This version has not been published. The existing v1.0.0 tag, archive names, assets, and installation links remain unchanged. Native Windows installer execution for the new version-output checks remains a separate verification gate; static tests and cross-builds do not establish native Windows/macOS Docker/TUI behavior. See [INSTALL.md](INSTALL.md#platform-coverage-and-limitations).

## 1.0.0

- Initial public release.
