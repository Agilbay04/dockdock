# dockdock branding

![dockdock supplied pixel logo](../assets/branding/logo.png)

## Provenance

The logo is the user-supplied `dockdock-logo` PNG attachment, 2250 × 2250 RGBA. Its original attachment SHA-256 is `93dd2bec1e7fa8956c7a38402bcb81a21cab402e677688b4a414435fa277a850`.

- `assets/branding/logo-source.png` preserves the complete decoded RGBA pixels, re-encoded without title, creation time, DPI or other ancillary metadata.
- `assets/branding/logo-transparent.png`, used by the project README, preserves the full cropped RGBA artwork with a 32-pixel transparent margin (1904 × 1338). Opaque black outlines and both tail tips are retained; the background is not flattened.
- `assets/branding/logo.png` includes the complete opaque artwork, cropped using its alpha bounds `(205, 488, 2045, 1762)` (1840 × 1274 pixels). It is composited on white with a 32-pixel margin (display size 1904 × 1338) for clear black outlines on both light and dark README themes; source RGBA pixels remain available in `logo-source.png`.
- No usable SVG source was available. These PNGs are not represented as an original SVG, and no vector source has been fabricated.

The supplied image is pixel artwork, not a generic replacement whale. Terminal artwork samples its full 26 × 18 grid and doubles each pixel horizontally: 52 ASCII columns × 18 lines. Opaque black outlines map to `#`, dark blue to `+`, light blue to `=`, white to `@`, and gray to `.`. Only transparent background maps to spaces. This preserves both tail tips and the connecting neck; black artwork must not be mistaken for transparency. Color shading and antialiased edges are necessarily reduced.

## Command contract

- `dockdock --version` with noninteractive output remains **exactly** `dockdock v1.3.0\n`. Keep using this single-line machine-readable probe for installer/version validation; never parse a logo banner as a version.
- With an interactive terminal, `--version` displays the shared logo followed by the version.
- `dockdock --about` is the stable, Docker-free human-display entry point for all output streams (including redirected installer-completion output). On successful standalone invocation it exits 0, writes no stderr, and writes exactly `buildinfo.Logo + "\n\ndockdock " + buildinfo.DisplayVersion + "\n"` to stdout. The logo has no trailing newline internally; each of its 18 lines has 52 columns, including spaces. No ANSI escapes or Unicode block characters are emitted. Docker backend construction is bypassed.
- `--help` documents `--about`. Unknown flags and positional arguments remain errors; do not use `--about` as a validation shortcut.
- The v1.3.0 dashboard header uses a separate three-line, 13-column plain-ASCII whale outline beside the name/version. It does not replace or resize the faithful 18-line artwork. Header CPU/RAM symbols retain text labels and require no Nerd Font; see [Header host monitor](host-monitor.md).
- The TUI Help pane has a short About section with the version and `dockdock --about` pointer, not the 18-row logo. First-page commands retain their priority, and End still reaches the final Safety section. Navigation and the Close control remain available at 76 × 22. The full faithful logo is reserved for the human CLI banner.

## Asset SHA-256

- `logo-source.png`: `3ca9ff1301ee1bc25c88aa6213670fa7a56ed5da45073978ab2ba569ffcb7f83`
- `logo-transparent.png`: `1f702313efb3e69d69659dc3079addc8ac800d03e02d05210cd8b6032813ca85`
- `logo.png`: `7fab8fb2dfa947d07ffbff044718cf55fee53f6b18b6350e8db778dcda8dfbe5`
