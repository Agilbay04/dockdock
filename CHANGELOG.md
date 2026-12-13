# Changelog

## 1.1.0 — 2026-12-13

### Added

- Automatically register the installer-selected directory in user PATH by default: supported Bash/Zsh/Fish startup files on Linux/macOS and User PATH on Windows.
- Add `--no-path` / `-NoPath` opt-outs, retain explicit upgrade intent and existing Windows `-AddToUserPath` compatibility, and preserve unrelated PATH/profile content.
- Show the canonical ASCII whale, verified installed version and concise installation/PATH/next-step summary without re-executing the promoted target.

### Compatibility

Automatic PATH registration is a new installer default; current terminals may still require reopening. Published v1.0.2 assets are unchanged and keep their older manual/opt-in behavior. Hosted native installer/unit checks remain distinct from actual Windows registry/ACL and native Docker/TUI coverage.

## 1.0.2 — 2026-12-11

### Fixed

- Fill selected table rows across their complete hit area, including secondary lines and padding; preserve lifecycle foreground colors without slate-background gaps.
- Match sidebar focus to its two-line clickable tile and give focused disabled Actions a visible selection without enabling them.
- Highlight only the active form input and show the Compose editor caret only while text owns focus; Save/Cancel focus does not edit source.
- Fill selected source-picker rows through long and wide filename truncation.

### Changed

- Refresh the compact four-image README gallery with actual read-only Docling, Mailpit and Elasticsearch sessions.

### Distribution

Six Linux/macOS/Windows amd64/arm64 archives and checksum-bound installation helpers. Previous release tags and assets remain unchanged. Native Docker/TUI coverage remains Linux/amd64; cross-builds and installer smoke are not native Windows/macOS application certification.

## 1.0.1 — 2026-12-10

### Fixed

- Preserve multiline Compose paste from terminals that send lone carriage returns. Existing CRLF pairs, indentation, Unicode, and literal backslash sequences are retained; paste still requires an explicit Save and never runs Compose Up.
- Improve resource-information readability in tables, Selected, Inspect, and Stats with kind-specific labels, individual port bindings, bounded consumer lists, and adaptive panel sizing.
- Preserve legitimate hexadecimal resource names and keep core fields/metadata warnings visible when Selected has limited vertical space.
- Apply state-aware action availability consistently across menus, shortcuts, toolbars and confirmations.
- Fix compatible CI fixtures for current branding and action availability without weakening legacy compatibility coverage.

### Changed

- Human-facing CLI and dashboard versions now include one `v` prefix: `dockdock v1.0.1`. Snapshot and manifest versions remain numeric: `1.0.1`.
- Newly built archives use `dockdock_v1.0.1_OS_ARCH.ext`. Automation that parses `--version` or constructs archive filenames must account for the new prefix.
- Offline installers recognize both legacy no-`v` and new single-`v` version output while retaining existing validation and replacement guards.
- Add review-before-run online bootstraps for Unix/Python and Windows/PowerShell, with same-release checksum verification and explicit version pinning.
- Render the supplied whale faithfully as a 52×18 terminal logo while preserving strict machine-readable version output.
- Keep the screenshot gallery to four focused, actual terminal captures.

### Distribution status

Release documentation targets v1.0.1 archives and standalone installers; the published v1.0.0 tag and assets remain unchanged. Historical native installer/CI results are not confirmation of this commit's native checks. Cross-builds and installer smoke do not establish native Windows/macOS Docker/TUI behavior or Windows private-registry ACL safety. See [INSTALL.md](INSTALL.md#platform-coverage-and-limitations).

## 1.0.0

- Initial public release.
