# Install dockdock

Download from [the latest release](https://github.com/Agilbay04/dockdock/releases/latest),
or select [v1.0.0](https://github.com/Agilbay04/dockdock/releases/tag/v1.0.0).
End users need neither Go nor a repository clone. Download files first, check
hashes and review any installer scripts before running them; never pipe a
network response into a shell. Installers execute the supplied binary's `--version`.

## Choose your download

Use the archive for **both your OS and CPU**. `amd64` means x86-64 (Intel/AMD);
`arm64` means ARM64, including Apple Silicon. Check your system architecture
with `uname -m` on Linux/macOS or Windows Settings → System → About.
The following links are pinned to v1.0.0; keep archives, checksums and helpers
from the **same release** when upgrading.

| OS | CPU | v1.0.0 archive |
| --- | --- | --- |
| Linux | x86-64 | [dockdock_1.0.0_linux_amd64.tar.gz](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/dockdock_1.0.0_linux_amd64.tar.gz) |
| Linux | ARM64 | [dockdock_1.0.0_linux_arm64.tar.gz](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/dockdock_1.0.0_linux_arm64.tar.gz) |
| macOS | Intel | [dockdock_1.0.0_darwin_amd64.tar.gz](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/dockdock_1.0.0_darwin_amd64.tar.gz) |
| macOS | Apple Silicon | [dockdock_1.0.0_darwin_arm64.tar.gz](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/dockdock_1.0.0_darwin_arm64.tar.gz) |
| Windows | x86-64 | [dockdock_1.0.0_windows_amd64.zip](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/dockdock_1.0.0_windows_amd64.zip) |
| Windows | ARM64 | [dockdock_1.0.0_windows_arm64.zip](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/dockdock_1.0.0_windows_arm64.zip) |

| Additional release file | Purpose |
| --- | --- |
| [SHA256SUMS](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/SHA256SUMS) | Archive, manifest, installer-helper and license hashes |
| [manifest.json](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/manifest.json) | Binary/archive/source hashes and build metadata |
| [install.sh](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/install.sh) | Optional Unix installer entrypoint |
| [install.py](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/install.py) | Unix installer implementation |
| [release.py](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/release.py) | Required Unix installer support module |
| [install.ps1](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/install.ps1) | Optional Windows installer |
| [LICENSE](https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/LICENSE) | License text |

Save linked files as files, not the HTML release page. For the optional Unix
installer, download **all three** raw helper files (`install.sh`, `install.py`,
`release.py`) into one folder. Windows needs only `install.ps1`. Review those
files before execution. Manual installation below needs no helper or Python.

## Verify your archive

Download `SHA256SUMS` from that same official release. From the download folder,
calculate the archive hash, then compare the entire hexadecimal digest against
its exact filename's line in `SHA256SUMS`:

```sh
# Linux example
sha256sum dockdock_1.0.0_linux_amd64.tar.gz
# macOS example (choose arm64 or amd64 as appropriate)
shasum -a 256 dockdock_1.0.0_darwin_arm64.tar.gz
```

```powershell
# Windows example
Get-FileHash -Algorithm SHA256 .\dockdock_1.0.0_windows_amd64.zip
Get-Content .\SHA256SUMS
```

Stop on any mismatch. These same-origin checksums detect corruption; they are
**not independent authentication**, a signature, or protection against a
compromised release account. The manifest is metadata, not a trust anchor.
The checksum list covers the six archives, manifest, all standalone installer
helpers and license. Verify each downloaded helper as well as the archive before
execution; still obtain and review them from the trusted official release.

## Manual installation (no helper required)

After checking the archive, extract it into a new empty folder using your OS
archive tool (`tar -xzf ARCHIVE.tar.gz` on Linux/macOS; **Extract All** for a
Windows ZIP). Unix archives contain only `dockdock`; Windows ZIPs contain only
`dockdock.exe`. Move that executable into a private, user-owned bin directory:
`$HOME/.local/bin` on Linux/macOS or `%LOCALAPPDATA%\dockdock\bin` on Windows.
Create the destination if needed; do not overwrite an existing binary without
explicitly deciding to upgrade. On Unix ensure the file is executable
(`chmod u+x dockdock` before moving it). No sudo, Go, clone or Python is needed.
Use the PATH commands in the OS sections below, then run `dockdock --version`,
`dockdock --check` and `dockdock`. Manual copying does not apply the optional
installer's archive, destination or atomic-upgrade guards.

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
  CLI reports backend setup/check errors rather than installing or starting it.

Assets are **unsigned**; macOS assets are **not notarized**. These are script
installers, not MSI/DMG GUI installers. Follow your OS/organization's security
policy. Do not disable Gatekeeper, SmartScreen or execution-policy protections
to make an untrusted binary/script run. Signing/notarization and native runtime
verification are separate release gates, not consequences of cross-compilation.

## Linux / macOS: optional offline installer

Choose `linux` for Linux or `darwin` for macOS, and `amd64` for x86-64 or `arm64`
for ARM64 (including Apple Silicon). Do not use a foreign-OS archive just because
the CPU matches. Use the downloaded, verified archive and reviewed same-version
helpers described above. Run from their shared folder.

```sh
sh ./install.sh --source /absolute/path/to/dockdock_1.0.0_linux_amd64.tar.gz
# Recommended: supply the expected archive hash from the release checksum list:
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

## Windows: optional offline installer

Use the ZIP matching the intended executable architecture (`amd64` or `arm64`).
Run a locally reviewed script using your normal permitted PowerShell policy:

```powershell
.\install.ps1 -Source 'C:\local\dockdock_1.0.0_windows_amd64.zip'
# Recommended archive checksum from the release checksum list:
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
Windows path has passed hosted native build/installer smoke. Staged version
verification precedes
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

## Platform coverage and limitations

Tooling tests use temporary bin directories and the existing local Linux binary;
they never install into the real user bin or edit PATH persistently. Tests cover
checksum rejection, raw/archive installation, invocation through an isolated
PATH, explicit replacement, failed-upgrade preservation, symlink rejection,
version/name validation, malicious archive entries, source-replacement checksum
bypass regressions for raw and TAR artifacts, nonblocking special-file rejection,
and deterministic packaging.

Hosted CI has passed native Linux/macOS unit tests, race checks, vet and Unix
installer tests, plus native Windows build and PowerShell installer smoke.
Windows smoke covers raw/ZIP installation and upgrades, hidden paths and
junction rejection. Linux/amd64 has real Docker/terminal coverage. Cross-builds
for all six targets do not establish every architecture's runtime behavior;
macOS/Windows Docker/TUI integration and Windows application security-suite/ACL
coverage remain unverified.

**Known source portability concern:** `internal/docker/registry.go` currently rejects
registry permission bits outside private Unix-style `0600`. Windows permission
reporting/ACL behavior needs native review and tests; Compose registry persistence
must not be advertised as verified on Windows until resolved. Installer scripts
do not modify application code or loosen its privacy checks. Also verify the
native terminal/mouse behavior, Docker CLI/engine connectivity, Compose plugin,
registry/editor persistence and filesystem permissions on each target OS before
claiming full cross-platform runtime support.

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
