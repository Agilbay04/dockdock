# Installation and local release preparation

`dockdock` is a terminal application, not a Docker replacement. The intended
repository is https://github.com/Agilbay04/dockdock. **No release assets are
published yet**; preparing version **1.0.0** does not publish it. When releases
are published, choose the matching OS/CPU archive from that repository's Releases
page and obtain reviewed installer helpers from the same trusted release/source.
Do not assume any particular release URL or checksum exists today.

Until then, obtain a trusted local artifact and installer helpers from the
maintainer. End users do not need a repository clone or Go. Unix installers need
`install.sh`, `install.py` and `release.py` side by side in a local folder; Windows
needs `install.ps1`. The examples below run from that helper folder, not a cloned
repository. Never run untrusted artifacts: installation executes `--version`.

## Runtime prerequisites

- A supported OS/CPU artifact, an interactive terminal, and Docker CLI on PATH
  with permission to reach an already-running Docker engine. Use your chosen
  Docker installation's supported setup; this installer does not install Docker,
  start its daemon, change Docker contexts, or configure permissions.
- Docker Compose plugin (`docker compose`) for Compose workflows.
- No Go or Python is needed to run the compiled application. For the POSIX
  installer only, use Python **3.9+**, `sh`, and keep `install.sh`, `install.py`,
  and `release.py` together. Windows installation uses Windows PowerShell 5.1+
  or PowerShell on Windows and `install.ps1`; Python is not needed there.
- `dockdock --version` and `dockdock --help` do not require Docker. `dockdock
  --check` checks the configured endpoint and exits nonzero if Docker is missing
  or inaccessible. Interactive mode requires terminal stdin/stdout. The current
  CLI reports backend setup/check errors rather than installing or starting it;
  exact diagnostics depend on the final application source.

Assets are **unsigned**; macOS assets are **not notarized**. These are script
installers, not MSI/DMG GUI installers. Follow your OS/organization's security
policy. Do not disable Gatekeeper, SmartScreen or execution-policy protections
to make an untrusted binary/script run. Signing/notarization and native runtime
verification are separate release gates, not consequences of cross-compilation.

## Build local release artifacts (maintainer)

After application edits are frozen and application tests have passed:

```sh
python3 scripts/release.py
# Equivalent, using the Go executable available on PATH:
make release
# Or: make release GO=/path/to/go
make tooling-test
```

Use the Go toolchain declared in `go.mod`, available as `go` on PATH.
Run maintainer commands from the source checkout; installer examples are separate.
Dependencies must already be cached: the script sets `GOPROXY=off`,
`GOSUMDB=off`, `GOTOOLCHAIN=local`, disables workspace/environment Go settings,
and performs no automatic dependency/toolchain download. Missing cached
modules/toolchains fail the build; provision them separately only if authorized.

The script reads the actual `internal/buildinfo/version.go` Version constant, builds and
runs a native `--version` probe to confirm it, then builds with `CGO_ENABLED=0`,
`-trimpath`, `-buildvcs=false`, and stripped symbols/empty build ID. Targets:

| OS token | CPUs | Format | Only archive entry |
| --- | --- | --- | --- |
| linux | amd64, arm64 | `.tar.gz` | `dockdock` |
| darwin (macOS) | amd64, arm64 | `.tar.gz` | `dockdock` |
| windows | amd64, arm64 | `.zip` | `dockdock.exe` |

Default output: ignored `dist/v1.0.0/`, containing six archives named
`dockdock_1.0.0_OS_ARCH.EXT`, `manifest.json`, and `SHA256SUMS`.
`SHA256SUMS` covers the archives and manifest; manifest records binary hashes,
archive hashes, source-file hashes, version and actual Go toolchain. It has no
wall-clock timestamps. ZIP/TAR/GZIP metadata is normalized. Repeated builds
with unchanged source, cached modules, toolchain and Python/compression runtime
are intended to be byte-identical; different toolchains/compressors are not
promised identical. Changing source during a build aborts promotion if the
before/after source fingerprint differs; always freeze source anyway.

Output is staged then promoted to a **new** directory; existing output is never
silently replaced. To repeat, choose `--out /new/local/directory`. `--source`
can select an immutable source copy. No Git remote, tag, upload, registry login,
CI secret, Docker operation or global installation is involved.

## Offline Linux / macOS install

Choose `linux` for Linux or `darwin` for macOS, and `amd64` for x86-64 or `arm64`
for ARM64 (including Apple Silicon). Do not use a foreign-OS archive just because
the CPU matches. Obtain the artifact and expected hash through a trusted local
handoff; an unauthenticated `SHA256SUMS` alongside a file is not a signature.

```sh
sh ./install.sh --source /absolute/path/to/dockdock_1.0.0_linux_amd64.tar.gz
# Optional: paste the archive's independently trusted SHA256 value:
sh ./install.sh --source /absolute/path/to/artifact.tar.gz --sha256 HEX_DIGEST
# A local binary can also be used:
sh ./install.sh --source /absolute/path/to/dockdock
```

Default destination is `$HOME/.local/bin/dockdock`, without sudo. `--bin-dir`
accepts an explicit alternate user-owned directory for isolated testing.
Install directories must not be group/world writable or contain symlink
components. A user-owned directory at mode `0775` is rejected deliberately.
Inspect its owner/mode first (`ls -ld "$HOME/.local/bin"`). If it is your
intentionally private bin directory, `chmod go-w "$HOME/.local/bin"` removes
only group/other write bits, non-recursively; do not use sudo or weaken the guard.
Only make that change yourself after confirming the directory should be private.

The supplied source is opened once without following a final symlink; special
files (including FIFOs) are rejected without waiting for a writer. The optional
SHA256 and archive decoding use the same bounded byte snapshot. Artifact input
is capped at **129 MiB**, including archive overhead; the executable is capped
at **128 MiB**. Archives must contain exactly the expected root regular binary;
links, traversal, duplicate entries, and oversized binaries are rejected. No
archive paths are extracted to disk. The installer stages on the destination
filesystem, verifies `--version`, then atomically promotes; failed staging does
not replace the old binary. Existing destinations are refused by default;
inspect the destination and use **`--force`** only when intentionally upgrading
or replacing it. A symlink/non-file target is always refused.

To make `dockdock` resolve as a command **in this shell**:

```sh
export PATH="$HOME/.local/bin:$PATH"
dockdock --version
dockdock --check
dockdock
```

The installer prints the exact export for a custom location. It never edits
shell profiles. If you want persistence, manually add the export to your own
shell's startup configuration, then open a new terminal. Check `command -v
dockdock` to detect an older command shadowing this installation. The application
will still need Docker access in that terminal.

## Offline Windows install

Use the ZIP matching the intended executable architecture (`amd64` or `arm64`).
Run a locally reviewed script using your normal permitted PowerShell policy:

```powershell
.\install.ps1 -Source 'C:\local\dockdock_1.0.0_windows_amd64.zip'
# Optional independently trusted archive checksum:
.\install.ps1 -Source 'C:\local\artifact.zip' -Sha256 'HEX_DIGEST'
# Explicit upgrade, with optional persistent USER PATH change:
.\install.ps1 -Source 'C:\local\artifact.zip' -Force -AddToUserPath
```

A local `.exe` is also accepted. TAR archives are not accepted on Windows.
Default destination is `%LOCALAPPDATA%\dockdock\bin\dockdock.exe`; no elevation
is needed for the normal user-owned destination. `-BinDir` supports an isolated
user-owned test directory. ZIP validation permits only one root regular
`dockdock.exe`, never arbitrary extraction. A single shared-read FileStream
supplies a bounded in-memory snapshot for both optional SHA256 verification and
ZIP/raw payload decoding (129 MiB artifact / 128 MiB executable caps). This
Windows path is statically reviewed but remains locally unexecuted without
PowerShell/native Windows. Staged version verification precedes
same-directory atomic move/replace; locked files or unsupported filesystems may
cause replacement to fail, leaving installation unsuccessful rather than
silently falling back to a non-atomic overwrite. Close dockdock before upgrading.

PATH is unchanged unless you explicitly supply **`-AddToUserPath`**. Without it,
the installer prints a session-only command; for the default destination it is:

```powershell
$env:Path = "$env:LOCALAPPDATA\dockdock\bin;" + $env:Path
dockdock --version
Get-Command dockdock
```

After opting into persistent user PATH, open a new terminal. The installer does
not edit machine PATH or current-session PATH. No policy bypass flags are needed
or suggested here.

## Uninstall only the installed executable

First identify the exact installed path (`command -v dockdock` / `Get-Command
dockdock`) and verify that it is the binary you deliberately installed. Close
running instances. For the default locations only:

```sh
rm -- "$HOME/.local/bin/dockdock"
```

```powershell
Remove-Item -LiteralPath "$env:LOCALAPPDATA\dockdock\bin\dockdock.exe"
```

For custom destinations, remove only that exact executable after inspection.
Do not recursively delete shared bin directories. If you manually added a PATH
entry (or opted into Windows user PATH), optionally remove only that exact entry
from your own configuration. Docker containers/images/volumes/networks, Docker
configuration and dockdock's project registry are **not** removed. The registry
under your OS user-config directory is retained intentionally.

## Verification and remaining release gates

Tooling tests use temporary bin directories and the existing local Linux binary;
they never install into the real user bin or edit PATH persistently. Tests cover
checksum rejection, raw/archive installation, invocation through an isolated
PATH, explicit replacement, failed-upgrade preservation, symlink rejection,
version/name validation, malicious archive entries, source-replacement checksum
bypass regressions for raw and TAR artifacts, nonblocking special-file rejection,
and deterministic packaging.

Linux/amd64 installer execution is tested; actual Windows, macOS and Linux/arm64
runtime behavior is not established by cross-builds. PowerShell was unavailable
on the preparation host: its syntax and runtime remain untested locally. Prepared
CI includes native Windows installer smoke, not native application security-suite
coverage. No hosted CI pass is claimed. Final source must be frozen, rebuilt and
verified separately before distribution; historical baseline artifacts are not
a finished release.

**Known source portability concern:** `internal/docker/registry.go` currently rejects
registry permission bits outside private Unix-style `0600`. Windows permission
reporting/ACL behavior needs native review and tests; Compose registry persistence
must not be advertised as verified on Windows until resolved. Installer scripts
do not modify application code or loosen its privacy checks. Also verify the
native terminal/mouse behavior, Docker CLI/engine connectivity, Compose plugin,
registry/editor persistence and filesystem permissions on each target OS before
claiming full cross-platform runtime support.
