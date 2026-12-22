# Install dockdock

## Quick online installation

### Automatic PATH and completion in v1.5.0

The v1.5.0 installers register user PATH by default and print the canonical ASCII
whale plus verified installed version. Each online bootstrap still uses the
checksum-verified offline helper from the selected release. Pinning v1.0.x keeps
that older helper's completion output; older Unix helpers require manual PATH,
while the Windows bootstrap can request their existing `-AddToUserPath` support.

Default behavior for v1.5.0 online and offline helpers:

- **Linux/macOS:** the selected user bin directory is registered automatically
  for supported Bash, Zsh and Fish startup. Bash uses `.bashrc` plus the first
  existing `.bash_profile`, `.bash_login` or `.profile` (creating `.bash_profile`
  only when none exists). Zsh uses `.zshrc` and `.zprofile` under `ZDOTDIR` or
  HOME; Fish uses `fish/conf.d/dockdock-path.fish` under `XDG_CONFIG_HOME` or
  `~/.config`. Existing content is retained and repeated setup is
  idempotent. Unknown shells, unsafe paths or unsafe startup files require the
  printed manual fallback rather than guessing or following redirected files.
- **Windows:** User PATH is updated automatically, preserving unrelated entries;
  Machine PATH is never edited. `-AddToUserPath` remains compatible.
- **Opt out:** use `--no-path` on Unix or `-NoPath` on Windows. These options
  are supported by v1.5.0; older pinned helpers may differ, so check their help.
  Windows also accepts `-AddToUserPath:$false`; `-NoPath` wins if both are supplied.
- **Completion:** the canonical ASCII whale and the version already verified
  before binary promotion are shown, followed by install location, PATH result
  and next step. Branding never re-executes the promoted target.
- **Activation:** reopen the terminal. Fully quit/reopen Windows Terminal or
  VS Code, not just a new tab. No child installer can update its parent shell.
- **Partial failure:** if binary installation succeeds but PATH setup is refused
  or fails, use the displayed full-path executable; do not assume a rollback or
  repeat an overwrite blindly. Inspect the message before retrying.

The manual OS walkthroughs below target v1.5.0 and remain useful when automatic
registration is opted out or unavailable.

### Published release downloads

Download the standalone bootstrap from the latest stable release, or use
[manual installation](#manual-installation-no-python) for v1.5.0.

Use a normal terminal, not Administrator/root. Download to a file, optionally
review it in an editor, then run it. **Do not pipe downloads into a shell.**
Only copy the block for your OS. Both resolve latest once and pin every asset
to that tag, or accept an explicit strict `vX.Y.Z` version.

### Linux and macOS — Python 3.9+ at install time

Bash/Zsh; requires `curl`, HTTPS connectivity and **Python 3.9+ with its standard
library**. dockdock itself does not need Python. No Go, Git, clone or sudo.

```sh
curl --fail --location --proto '=https' --output install-online.py https://github.com/Agilbay04/dockdock/releases/latest/download/install-online.py
python3 ./install-online.py
```

Optional review between commands: open `install-online.py` in your editor.
`python3 ./install-online.py --help` lists options. To deliberately pin or
upgrade, run `python3 ./install-online.py --version v1.5.0` and add `--force`
**only** when replacing an inspected existing executable. `--bin-dir` selects a
private user-owned bin directory; `--architecture amd64` / `arm64` overrides CPU
detection. On Apple Silicon use a native terminal rather than Rosetta unless
you deliberately want the translated Intel build.

The default target is `~/.local/bin/dockdock`. Verify without PATH:

```sh
"$HOME/.local/bin/dockdock" --version
```

PATH is registered persistently by default. Open a new terminal, or use this
manual session-only fallback in the current Bash/Zsh terminal:

```sh
export PATH="$HOME/.local/bin${PATH:+:$PATH}"
```

This session fallback does not edit startup files. The installer has already
configured persistent startup for a supported safe profile; a child Python
process cannot update the parent shell. If registration was skipped or refused, use the
[Linux shell instructions](#4-make-path-persistent-for-your-usual-shell) or
[macOS shell instructions](#4-keep-path-after-closing-terminal), which preserve
Bash login-file precedence and honor Zsh `ZDOTDIR`. In Fish, instead use
`fish_add_path "$HOME/.local/bin"` in Fish. Use `--no-path` to keep startup files
unchanged; older v1.0.x Unix helpers always need manual PATH setup.

### Windows — normal PowerShell 5.1+

Requires Windows PowerShell 5.1+ or PowerShell on Windows, HTTPS/TLS 1.2 support,
and OS/organization policy permitting the reviewed script. No Python or admin.

```powershell
Invoke-WebRequest -UseBasicParsing -Uri 'https://github.com/Agilbay04/dockdock/releases/latest/download/install-online.ps1' -OutFile '.\install-online.ps1'
.\install-online.ps1
```

Optional review between commands: `notepad .\install-online.ps1`.
Use `Get-Help .\install-online.ps1 -Detailed` for options. Defaults detect the
**OS** CPU (including WOW64), not just process bitness; if detection fails,
check Settings → System → About and explicitly select `-Architecture amd64` or
`-Architecture arm64`. Only 64-bit AMD64/ARM64 operating systems are supported.
To pin/upgrade: `.\install-online.ps1 -Version v1.5.0` with `-Force` only for
intentional replacement. `-BinDir` selects another user bin.

Default full-path verification (quoted paths require `&`):

```powershell
& "$env:LOCALAPPDATA\dockdock\bin\dockdock.exe" --version
```

User PATH is registered automatically. Completely restart the terminal host to
activate it, or use this fallback for the current PowerShell process only:

```powershell
$env:Path = "$env:LOCALAPPDATA\dockdock\bin;" + $env:Path
```

The verified offline helper preserves existing User PATH entries, avoids
duplicates and reads back the result. `-AddToUserPath` remains compatible but is
no longer required; `-NoPath` or `-AddToUserPath:$false` opts out. It
never edits Machine PATH or the parent process's PATH. **Completely restart
Windows Terminal/PowerShell or VS Code**, not merely a new tab, then run
`Get-Command dockdock -All` and `dockdock --version`.
Older v1.0.x offline helpers require `-AddToUserPath` to persist User PATH and
do not recognize the new `-NoPath` switch.
If execution policy blocks scripts, follow your organization policy or the
manual fallback; do not bypass policy, SmartScreen, or other security controls.

### What the online installer verifies

- Supported OS/CPU, strict release tag, public stable metadata, unique safe
  asset names and exact same-repository/same-tag download URLs.
- Bounded HTTPS responses and allowlisted GitHub redirects only; failures stop
  rather than extracting partial downloads. Metadata/manifest/checksums/helpers
  are capped at 2 MiB each; an archive is capped at 129 MiB.
- Unique, well-formed exact filename SHA256 entries. The same-release manifest
  must agree with the selected archive name, OS/CPU, release and hash. Both legacy
  `dockdock_1.0.0_...` and new `dockdock_v1.5.0_...` naming are supported **when
  present in that release**.
- Every downloaded offline helper (`install.py` + `release.py` on Unix;
  `install.ps1` on Windows) is SHA256-verified **before import/execution** in a
  fresh private temporary workspace. The archive hash is then passed into that
  same-release offline installer's immutable-snapshot checks, strict extraction,
  destination guards and atomic promotion. No duplicate extraction logic.

Checksums come from the same release account: they detect corruption, not
independent publisher authenticity. Review and trust the downloaded bootstrap
itself before running it. Assets are unsigned/not notarized; respect OS policy.
Completion output comes from the selected release's verified offline helper.
New helpers show the canonical ASCII whale, verified version, installation
location, PATH result and next step; older helpers retain their original output.
Branding uses trusted static text and the staged version probe, never another
execution of the promoted binary. Strict staged `--version` validation remains unchanged.

Nothing installs Docker, starts its daemon or changes Docker data/configuration.
New helpers modify only the supported per-user PATH configuration unless opted
out; they do not edit global shell files or Machine PATH. An existing executable is refused without the
explicit force switch; symlink/junction/non-file targets remain refused even
with force. If full-path `--version` works but the short command does not, fix
[PATH lookup](#if-a-command-does-not-work), not the installation. Once installed,
run `dockdock --check` to diagnose separately configured Docker connectivity.

## Manual installation (no Python)

This secondary fallback downloads the **binary for your OS and CPU** directly.
You do not need Go, Git, a repository clone, Python, or administrator access.
The manual walkthrough below uses **v1.5.0** throughout; do not
mix archives/checksums/helpers from different releases.

- [Before you start](#before-you-start)
- [Windows — PowerShell](#windows--powershell)
- [Linux — Bash or Zsh](#linux--bash-or-zsh)
- [macOS — Zsh or Bash](#macos--zsh-or-bash)
- [If a command does not work](#if-a-command-does-not-work)
- [Optional offline installers](#optional-offline-installers)
- [Upgrade](#upgrade)
- [Uninstall](#uninstall)
- [Platform coverage and limitations](#platform-coverage-and-limitations)

## Before you start

1. Use an interactive terminal. Paste only the contents of command blocks, not
   a prompt such as `PS>`, `$`, or `❯`, and do not include the triple backticks.
2. **A folder address is not a command.** To open a folder, use a file manager;
   to change directory, use `Set-Location` in PowerShell or `cd` on Unix. Quoted
   executable paths in PowerShell need the call operator `&`.
3. Windows blocks below are for **PowerShell**, not CMD, Git Bash, or WSL.
   PowerShell environment variables use `$env:LOCALAPPDATA`, **not** the CMD
   syntax `%LOCALAPPDATA%`. In WSL, follow the **Linux** guide inside WSL instead.
4. Linux/macOS install blocks use **Bash or Zsh**. If your usual shell is Fish,
   type `bash` first for the installation, then use the Fish PATH note below.
5. For resource management, install/configure Docker separately using its
   supported instructions and make sure its engine is running and accessible.
   dockdock does not install Docker, start its engine, or change its permissions.
   Engine API operations use dockdock's built-in Go SDK; the Docker CLI is still
   required for Compose orchestration and context management. The `docker compose`
   plugin is required for Compose features. Compose Up pulls images missing from
   the selected daemon and does not build automatically; use the separate Build
   action for that. The Buildx plugin is optional, but needed for Build Cache
   reporting when Engine omits it and for the confirmed Prune Builder Cache
   action (`docker buildx version` checks availability). `--version` and `--help`
   work without Docker, so test installation with `--version` first.
6. The commands download from the project's [official v1.5.0 release](https://github.com/Agilbay04/dockdock/releases/tag/v1.5.0).
   Checksum verification detects corruption, **not independent authenticity**:
   the files and hashes come from the same release account. Trust that source
   before executing anything. Assets are unsigned; macOS binaries are not
   notarized. Do not disable SmartScreen, Gatekeeper, or execution-policy
   protections if your OS or organization blocks execution.

## Windows — PowerShell

### 1. Open PowerShell

Open **Windows Terminal → PowerShell** or **Windows PowerShell** normally,
**not as Administrator**. Windows PowerShell 5.1+ or PowerShell on Windows is
supported by these instructions. Keep the **same window** through steps 2–7:
variables created in one block are used by later blocks.

### 2. Select the CPU and create a download folder

Paste this entire block. First open **Settings → System → About → System type**:
choose `amd64` for a **64-bit OS with an x64-based Intel/AMD processor**, or
`arm64` for **Windows ARM64 with an ARM-based processor**. A 32-bit Windows OS
is not supported. Do not infer the OS architecture from whether your PowerShell
process is 32-bit or 64-bit. Type the selected token when the block prompts.
It then creates a fresh temporary folder.

```powershell
$ErrorActionPreference = 'Stop'
$arch = Read-Host 'Archive CPU: enter amd64 or arm64 (check Settings > System > About)'
if ($arch -cnotin @('amd64', 'arm64')) {
    throw 'Enter exactly amd64 or arm64 after checking your OS and processor.'
}
$archive = "dockdock_v1.5.0_windows_$arch.zip"
$release = 'https://github.com/Agilbay04/dockdock/releases/download/v1.5.0'
$workDir = Join-Path ([IO.Path]::GetTempPath()) ('dockdock-install-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $workDir | Out-Null
Set-Location -LiteralPath $workDir
Write-Output "Selected archive: $archive"
Write-Output "Download folder: $workDir"
```

Expected selection: `windows_amd64.zip` on Intel/AMD x64, or
`windows_arm64.zip` on Windows ARM64. The printed download-folder path is
**information**, not another command to run.

### 3. Download the ZIP and checksum list

```powershell
Invoke-WebRequest -UseBasicParsing -Uri "$release/$archive" -OutFile $archive
Invoke-WebRequest -UseBasicParsing -Uri "$release/SHA256SUMS" -OutFile 'SHA256SUMS'
```

Wait for both downloads to finish. On a download error, **stop here**; do not
extract or run a partial file.

### 4. Verify the exact ZIP

```powershell
$checksumLines = @(Get-Content -LiteralPath '.\SHA256SUMS' | Where-Object {
    ($_ -split '\s+', 2)[1] -ceq $archive
})
if ($checksumLines.Count -ne 1) { throw 'Expected exactly one checksum for this ZIP.' }
$expectedHash = ($checksumLines[0] -split '\s+', 2)[0]
if ($expectedHash -notmatch '^[A-Fa-f0-9]{64}$') { throw 'Invalid checksum format.' }
$actualHash = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash
if ($actualHash -ine $expectedHash) { throw 'Checksum mismatch. Stop; do not install.' }
Write-Output 'Checksum OK'
```

Continue **only** if it prints `Checksum OK`. On a mismatch, discard the
untrusted download and obtain the files again from the official release.

### 5. Extract and copy the executable

This creates the install directory automatically. You do **not** have to open
Explorer or manually move files. It refuses an existing installed target;
if that happens, use the [Upgrade](#upgrade) section instead.

```powershell
# Recheck before extraction, even if you accidentally skipped step 4.
if (-not $expectedHash -or (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ine $expectedHash) {
    throw 'Archive is not verified. Complete step 4 first.'
}
$binDir = Join-Path $env:LOCALAPPDATA 'dockdock\bin'
$exe = Join-Path $binDir 'dockdock.exe'
if (Test-Path -LiteralPath $exe) { throw "Already installed at $exe. See Upgrade." }
Expand-Archive -LiteralPath $archive -DestinationPath '.\extracted'
if (-not (Test-Path -LiteralPath '.\extracted\dockdock.exe' -PathType Leaf)) {
    throw 'dockdock.exe was not found in the extracted ZIP.'
}
New-Item -ItemType Directory -Path $binDir -Force | Out-Null
Copy-Item -LiteralPath '.\extracted\dockdock.exe' -Destination $exe
& $exe --version
```

Expected final output: **`dockdock v1.5.0`**. This full-path invocation does not
need PATH. If it fails, stop and inspect the error before changing PATH.
Manual extraction/copying does not provide the optional installer's strict
archive/destination checks or atomic upgrade behavior.

### 6. Enable the command in this PowerShell window

```powershell
$env:Path = "$binDir;" + $env:Path
Get-Command dockdock | Select-Object Name, Source
dockdock --version
```

`Source` should point to the `dockdock.exe` just installed under your local
AppData directory. If it points somewhere else, see [command shadowing](#wrong-version-or-an-older-installation-is-used).
This PATH change alone lasts **only for this process**.

### 7. Keep it available after closing the terminal

The following block **explicitly changes only your User PATH**, preserving
existing non-empty entries and avoiding a duplicate exact entry. It does not
change the machine/system PATH and needs no administrator permission.

```powershell
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$parts = @($userPath -split ';' | Where-Object { $_ })
if ($parts -notcontains $binDir) {
    [Environment]::SetEnvironmentVariable('Path', ((@($parts) + @($binDir)) -join ';'), 'User')
}
if (([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') -notcontains $binDir) {
    throw 'User PATH read-back failed.'
}
Write-Output 'User PATH saved. Close and reopen the terminal application.'
```

**Completely close Windows Terminal/PowerShell, then reopen it from the Start
menu.** If using VS Code's integrated terminal, restart VS Code as well. A new
tab inside an old host process can inherit its old PATH.

### 8. Verify from the newly opened terminal and run

These commands do not depend on variables from the previous window:

```powershell
Get-Command dockdock | Select-Object Name, Source
dockdock --version
docker version
docker compose version
dockdock --check
```

- `dockdock --version` must print `dockdock v1.5.0`.
- `docker version` must reach the server, not merely display the client version.
- `docker compose version` is needed for Compose features.
- `docker buildx version` is optional; Buildx provides the Build Cache fallback
  and the explicit builder-cache prune action.
- If the engine check succeeds, start the dashboard:

```powershell
dockdock
```

A working `--version` with a failing `--check` is a **Docker setup/connectivity**
problem, not evidence that dockdock needs reinstalling. Native Windows Docker/TUI
integration and private Compose-registry ACL behavior are not fully verified;
see [platform limitations](#platform-coverage-and-limitations).

## Linux — Bash or Zsh

### 1. Open a normal terminal and identify your CPU

Do not use `sudo`. Run:

```sh
uname -m
```

`x86_64`/`amd64` selects `linux_amd64`; `aarch64`/`arm64` selects `linux_arm64`.
The next block detects this automatically. If installing inside WSL, run these
Linux commands **inside WSL**, not in PowerShell.

### 2. Download, verify, extract, and install

Paste this **whole block** into Bash or Zsh. It runs in a subshell so error
handling and its variables do not alter your parent shell. It stops on failure,
refuses an existing binary, and needs neither Python nor an installer script.

```sh
(
    set -eu
    [ "$(uname -s)" = Linux ] || { printf '%s\n' 'Use the section for your OS.' >&2; exit 1; }
    case "$(uname -m)" in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) printf '%s\n' 'Unsupported CPU architecture.' >&2; exit 1 ;;
    esac
    bin_dir="$HOME/.local/bin"
    if [ -e "$bin_dir/dockdock" ] || [ -L "$bin_dir/dockdock" ]; then
        printf '%s\n' 'dockdock already exists. Stop and see Upgrade.' >&2
        exit 1
    fi
    work_dir="$(mktemp -d)"
    cd "$work_dir"
    archive="dockdock_v1.5.0_linux_$arch.tar.gz"
    release='https://github.com/Agilbay04/dockdock/releases/download/v1.5.0'
    printf 'Downloading %s\n' "$archive"
    curl --fail --location --output "$archive" "$release/$archive"
    curl --fail --location --output SHA256SUMS "$release/SHA256SUMS"
    expected="$(awk -v file="$archive" '$2 == file {print $1}' SHA256SUMS)"
    [ "${#expected}" -eq 64 ] || { printf '%s\n' 'Missing/invalid checksum.' >&2; exit 1; }
    printf '%s  %s\n' "$expected" "$archive" | sha256sum --check -
    tar -xzf "$archive"
    mkdir -p "$bin_dir"
    install -m 700 ./dockdock "$bin_dir/dockdock"
    "$bin_dir/dockdock" --version
)
```

Expected: the archive's checksum reports **`OK`**, then **`dockdock v1.5.0`**.
Downloads stay in the fresh temporary folder. Your system cleans temporary files
according to its own policy. Required command-line tools: `curl`, `tar`, `awk`,
`sha256sum`, `mktemp`, and `install`; install missing tools through your
distribution's supported package-management process, then retry.
Use a private user-owned bin directory. Manual installation does not apply the
optional installer's full archive/destination checks or atomic upgrade guards.

### 3. Enable PATH in this terminal

```sh
export PATH="$HOME/.local/bin${PATH:+:$PATH}"
command -v dockdock
dockdock --version
```

Expected command location: your home directory followed by `/.local/bin/dockdock`.

### 4. Make PATH persistent for your usual shell

This step **explicitly edits your own shell configuration**. Pick **one** block
matching your usual shell (check the configured shell with `printf '%s\n' "$SHELL"`).

**Bash** — add once to `~/.bashrc`:

```sh
line='export PATH="$HOME/.local/bin${PATH:+:$PATH}"'
grep -Fqx "$line" "$HOME/.bashrc" 2>/dev/null || printf '\n%s\n' "$line" >> "$HOME/.bashrc"
```

**Zsh** — add once to `${ZDOTDIR:-$HOME}/.zshrc`:

```sh
line='export PATH="$HOME/.local/bin${PATH:+:$PATH}"'
rc_file="${ZDOTDIR:-$HOME}/.zshrc"
grep -Fqx "$line" "$rc_file" 2>/dev/null || printf '\n%s\n' "$line" >> "$rc_file"
```

**Fish** — instead, run this in Fish (it persists its path configuration):

```fish
fish_add_path "$HOME/.local/bin"
```

### 5. Open a new terminal and check Docker

```sh
command -v dockdock
dockdock --version
docker version
docker compose version
dockdock --check
```

Confirm the expected binary location/version and Docker server access. Compose
is required only for Compose features. If Docker is inaccessible, fix that
connection/permission problem using your Docker setup's supported instructions;
do not work around it with `sudo dockdock` or world-writable socket permissions.

### 6. Start the dashboard

```sh
dockdock
```

## macOS — Zsh or Bash

### 1. Open Terminal and identify your CPU

Open **Applications → Utilities → Terminal** normally, without `sudo`.

```sh
uname -m
```

`arm64` selects Apple Silicon (`darwin_arm64`); `x86_64` selects Intel
(`darwin_amd64`). `darwin` means macOS, **not Linux**. On Apple Silicon, use a
native terminal rather than one opened under Rosetta when choosing the native
ARM64 build; `uname -m` under Rosetta can report `x86_64`.

### 2. Download, verify, extract, and install

Paste this **whole block** into Zsh or Bash. It refuses an existing installation
and stops before extraction if the checksum fails. macOS uses `shasum -a 256`,
not the Linux `sha256sum` command.

```sh
(
    set -eu
    [ "$(uname -s)" = Darwin ] || { printf '%s\n' 'Use the section for your OS.' >&2; exit 1; }
    case "$(uname -m)" in
        x86_64) arch=amd64 ;;
        arm64) arch=arm64 ;;
        *) printf '%s\n' 'Unsupported CPU architecture.' >&2; exit 1 ;;
    esac
    bin_dir="$HOME/.local/bin"
    if [ -e "$bin_dir/dockdock" ] || [ -L "$bin_dir/dockdock" ]; then
        printf '%s\n' 'dockdock already exists. Stop and see Upgrade.' >&2
        exit 1
    fi
    work_dir="$(mktemp -d)"
    cd "$work_dir"
    archive="dockdock_v1.5.0_darwin_$arch.tar.gz"
    release='https://github.com/Agilbay04/dockdock/releases/download/v1.5.0'
    printf 'Downloading %s\n' "$archive"
    curl --fail --location --output "$archive" "$release/$archive"
    curl --fail --location --output SHA256SUMS "$release/SHA256SUMS"
    expected="$(awk -v file="$archive" '$2 == file {print $1}' SHA256SUMS)"
    [ "${#expected}" -eq 64 ] || { printf '%s\n' 'Missing/invalid checksum.' >&2; exit 1; }
    printf '%s  %s\n' "$expected" "$archive" | shasum -a 256 --check -
    tar -xzf "$archive"
    mkdir -p "$bin_dir"
    install -m 700 ./dockdock "$bin_dir/dockdock"
    "$bin_dir/dockdock" --version
)
```

Expected: checksum **`OK`**, then **`dockdock v1.5.0`**. The download folder is
temporary. Required tools: `curl`, `tar`, `awk`, `shasum`, `mktemp`, and `install`.
If macOS blocks execution, follow its security policy. Do **not** disable
Gatekeeper or remove quarantine attributes just to force an unsigned,
non-notarized binary to run. Manual installation lacks the optional installer's
full archive/destination checks and atomic upgrade guards.

### 3. Enable PATH in this terminal

```sh
export PATH="$HOME/.local/bin${PATH:+:$PATH}"
command -v dockdock
dockdock --version
```

### 4. Keep PATH after closing Terminal

The usual macOS shell is **Zsh**. This block **explicitly edits your own `.zshrc`**
(or the file under a configured `ZDOTDIR`), and avoids adding the same line twice:

```sh
line='export PATH="$HOME/.local/bin${PATH:+:$PATH}"'
rc_file="${ZDOTDIR:-$HOME}/.zshrc"
grep -Fqx "$line" "$rc_file" 2>/dev/null || printf '\n%s\n' "$line" >> "$rc_file"
```

If you deliberately use **Bash** instead, **do not create `.bash_profile` blindly**:
Bash reads the first available login file in `.bash_profile`, `.bash_login`,
`.profile` order. The following block **explicitly edits the first existing file**
in that order, or creates `.bash_profile` only when none exists, preserving the
startup file your login setup already uses:

```sh
line='export PATH="$HOME/.local/bin${PATH:+:$PATH}"'
profile="$HOME/.bash_profile"
for file in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
    if [ -f "$file" ]; then profile="$file"; break; fi
done
grep -Fqx "$line" "$profile" 2>/dev/null || printf '\n%s\n' "$line" >> "$profile"
```

For Fish, run `fish_add_path "$HOME/.local/bin"` in Fish instead of either block
above. Custom shell setups may load a different file; use the file your shell
actually loads.

### 5. Completely close and reopen Terminal, then verify

```sh
command -v dockdock
dockdock --version
docker version
docker compose version
dockdock --check
```

`--version` must succeed independently of Docker. `docker version` must also
reach the server before managing resources; start/fix your separately installed
Docker engine if it cannot. `docker compose` is required for Compose features.
Buildx is optional; without it, the Build Cache fallback is unavailable when
Engine omits that category, and the builder-cache prune action cannot run. Other
Engine operations remain available.

### 6. Start the dashboard

```sh
dockdock
```

## If a command does not work

### Windows: `dockdock` is not recognized

First check the **file**, then bypass PATH to distinguish installation from
command lookup. These commands work in a new PowerShell window too:

```powershell
$exe = Join-Path $env:LOCALAPPDATA 'dockdock\bin\dockdock.exe'
Test-Path -LiteralPath $exe -PathType Leaf
```

- **`False`**: the executable is not at the expected location. Check that you
  extracted the Windows ZIP and copied `dockdock.exe` directly into `bin`, not a
  nested directory. Do not change PATH to hide a missing file.
- **`True`**: run it by full path:

```powershell
& $exe --version
```

If full-path `--version` succeeds, the executable works and command lookup needs
attention. Enable it in the **same** window, then check the permanent User PATH:

```powershell
$env:Path = "$(Split-Path -Parent $exe);" + $env:Path
Get-Command dockdock | Select-Object Name, Source
[Environment]::GetEnvironmentVariable('Path', 'User')
```

If the User PATH does not include the install directory, repeat Windows step 7
in the original window or first set `$binDir = Split-Path -Parent $exe` here.
Restart the terminal's host application completely afterward.

### Windows: PowerShell tries to import `%LOCALAPPDATA%`

That is CMD syntax and a folder address, not a PowerShell command. Do not run
`%LOCALAPPDATA%\dockdock\bin`. To **open** the installed folder in Explorer:

```powershell
explorer.exe "$env:LOCALAPPDATA\dockdock\bin"
```

To **enter** an existing folder instead:

```powershell
Set-Location -LiteralPath "$env:LOCALAPPDATA\dockdock\bin"
.\dockdock.exe --version
```

PowerShell does not run executables from the current folder merely by name;
use `./` or `.\`, the full path with `&`, or an appropriate PATH entry.

### Linux/macOS: `command not found`

```sh
ls -l "$HOME/.local/bin/dockdock"
"$HOME/.local/bin/dockdock" --version
```

If the file is absent, installation did not complete at that location. If the
full path works, reapply the session PATH export and fix the startup file for
the shell you actually use. If execution reports `Permission denied`, inspect
permissions/ownership first; for your own regular trusted binary only:

```sh
chmod u+x "$HOME/.local/bin/dockdock"
```

Do not use `sudo` or recursively change shared directories to fix command lookup.

### Wrong version or an older installation is used

PowerShell:

```powershell
Get-Command dockdock -All | Select-Object CommandType, Name, Source
```

Bash/Zsh:

```sh
type -a dockdock
command -v dockdock
```

An alias, function, other PATH directory, or shell cache may select another
command. Inspect that result before deleting anything. In Bash, `hash -r` clears
its command cache; in Zsh use `rehash`. Recheck with the intended full path.

### `--version` works, but `--check` fails

Check `docker version` from the **same terminal**, including its server section.
Review the selected context with `docker context show`. An absent Docker CLI,
stopped/inaccessible engine, endpoint settings, or missing permission is separate
from dockdock installation. Do not reinstall dockdock or switch contexts blindly.
A missing `docker compose` affects Compose features, not binary lookup/version.
A missing `docker buildx` affects the Build Cache fallback and builder-cache
prune action; it does not prevent installation or other Engine operations.

### Wrong architecture, blocked execution, or a small terminal

- `Exec format error`, an incompatible-Windows-app message, or `Bad CPU type`
  can indicate the wrong OS/CPU artifact. Recheck the OS and architecture;
  do not assume another platform's archive works because the CPU matches.
- Assets are unsigned and macOS assets are not notarized. Respect OS/organization
  policy; do not bypass protections or grant blanket trust.
- Run `dockdock` in an interactive terminal, not by double-clicking the binary
  or piping its output. Minimum size is **76 columns × 22 rows**;
  **144×42 or larger** is recommended for readable dialogs.

## Optional offline installers

The manual sections above need no downloaded scripts. The optional helpers add strict archive/member/size and destination
checks, staging/version checks, and explicit atomic replacement where supported.
They do **not** install Docker or bypass OS policy. Download helpers as files,
verify each against the same release's `SHA256SUMS`, and review them before use.
Never pipe a network response into a shell.

Download links for the optional files:

- [install.ps1](https://github.com/Agilbay04/dockdock/releases/download/v1.5.0/install.ps1) — Windows only.
- [install.sh](https://github.com/Agilbay04/dockdock/releases/download/v1.5.0/install.sh),
  [install.py](https://github.com/Agilbay04/dockdock/releases/download/v1.5.0/install.py), and
  [release.py](https://github.com/Agilbay04/dockdock/releases/download/v1.5.0/release.py)
  — Linux/macOS: keep **all three** together; Python **3.9+** is required for
  this optional installer, not for dockdock itself.
- [SHA256SUMS](https://github.com/Agilbay04/dockdock/releases/download/v1.5.0/SHA256SUMS)
  and [manifest.json](https://github.com/Agilbay04/dockdock/releases/download/v1.5.0/manifest.json).

From a folder containing the already verified archive and helpers, examples for
**amd64** (change the archive filename to `arm64` if that is your selected CPU):

```powershell
# Windows PowerShell: review/verify install.ps1 before running it.
.\install.ps1 -Source '.\dockdock_v1.5.0_windows_amd64.zip' -AddToUserPath
```

Run **only the block for your OS**, not both:

```sh
# Linux, Bash/Zsh:
sh ./install.sh --source ./dockdock_v1.5.0_linux_amd64.tar.gz
```

```sh
# macOS, Bash/Zsh:
sh ./install.sh --source ./dockdock_v1.5.0_darwin_amd64.tar.gz
```

The installers also accept the verified local
raw binary. Windows does not accept TAR archives. Supply `-Sha256` on Windows
or `--sha256` on Unix with the full expected **archive** digest for installer-bound
verification; never use the extracted binary's hash for an archive argument.
Windows defaults to `$env:LOCALAPPDATA\dockdock\bin`; Unix defaults to
`$HOME/.local/bin`. `-BinDir` / `--bin-dir` select a different user-owned directory.

v1.5.0 offline helpers also register PATH automatically and print the ASCII whale
and verified version. Use `-NoPath` on Windows or `--no-path` on Unix to opt out.
They do not update the parent process PATH. Reopen the terminal afterward; use
the manual PATH steps above only if needed.

Unix installer destinations must be user-owned and free of symlink components.
If an existing destination is group/world writable, the installer **tightens it
to mode `0700` and reports** `Secured install directory (mode 0700): <path>`
rather than aborting—this keeps the promoted executable from staying
replaceable by group/other members. This removes group/other access to the
**entire directory**, not just dockdock. If the directory is deliberately shared,
choose a dedicated private `--bin-dir` instead. A missing destination is created private.
If tightening fails (read-only or unusual filesystem), the error names the
directory and the fix: `chmod 700 "$HOME/.local/bin"`, or choose another
`--bin-dir`. Locations not owned by you, and any symlinked component, are
always rejected. Windows rejects links/junctions and
requires suitable user permissions. Locked files or unsupported filesystems can
make atomic replacement fail; installers do not silently fall back to unsafe
replacement. Bounds: 129 MiB artifact, 128 MiB binary; one expected root regular
binary per archive. The checksum and decode share a single captured input
snapshot rather than reopening an unchecked pathname.

## Upgrade

Close dockdock first. Obtain the new release's matching archive, checksum list,
and optional helpers from that **same** release; verify/review them. The first
install instructions deliberately refuse an existing executable. Do not delete
the old installation merely to get past this check.

Use the optional reviewed installer for an intentional replacement:

- Windows: add `-Force` to the applicable installer command; use `-NoPath` if
  you do not want automatic User PATH registration.
- Linux/macOS: add `--force`; use `--no-path` to skip startup-file edits.

An existing non-file/link target is refused even with the force option.
The helpers stage and version-check before promotion. Existing-file replacement
is atomic only on supported same-filesystem operations; failed/locked staging
must not be reported as success. Keep the old artifact if rollback is needed,
then verify the resolved command path and `dockdock --version` after upgrading.

## Uninstall

Close dockdock and inspect the exact installed executable first. For the default
locations **only**:

```powershell
Get-Command dockdock | Select-Object Name, Source
Remove-Item -LiteralPath "$env:LOCALAPPDATA\dockdock\bin\dockdock.exe"
```

```sh
command -v dockdock
rm -- "$HOME/.local/bin/dockdock"
```

Only run your OS's block. For a custom installation remove that exact binary,
not a whole shared directory. Optionally remove **only the dockdock bin entry**
from your User PATH or only the managed block between `# >>> dockdock PATH >>>`
and `# <<< dockdock PATH <<<` in affected startup files; do not erase unrelated
configuration or the rest of PATH. Docker resources/configuration and dockdock's Compose registration
metadata are retained intentionally.

## Platform coverage and limitations

Tooling tests use temporary bin directories and the existing local Linux binary;
they never install into the real user bin or edit PATH persistently. Tests cover
checksum rejection, raw/archive installation, invocation through an isolated
PATH, explicit replacement, failed-upgrade preservation, symlink rejection,
version/name validation, malicious archive entries, source-replacement checksum
bypass regressions for raw and TAR artifacts, nonblocking special-file rejection,
and deterministic packaging.

Hosted CI runs native Go unit tests, race checks and vet on Linux/macOS, native
Go unit tests and vet on Windows, Unix installer tests and Windows PowerShell
installer smoke (raw/ZIP installation and upgrades, hidden paths and junction
rejection). Treat hosted results as per-commit evidence: a local pass does not
certify another commit's native checks. Linux/amd64 has real Docker/terminal
coverage. Cross-builds and native unit suites do not establish every target's
runtime behavior: macOS/Windows Docker/TUI integration and Windows application
security-suite/ACL coverage remain unverified and need real hosts.

**Known source portability concern:** `internal/docker/registry.go` currently rejects
registry permission bits outside private Unix-style `0600`. Windows permission
reporting/ACL behavior needs native review and tests; Compose registry persistence
must not be advertised as verified on Windows until resolved. Installer scripts
do not modify application code or loosen its privacy checks. Also verify the
native terminal/mouse behavior, Docker CLI/engine connectivity, Compose plugin,
Buildx builder-cache fallback/prune, registry/editor persistence and filesystem
permissions on each target OS before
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

Default output: ignored `dist/v1.5.0/`, containing six archives named
`dockdock_v1.5.0_OS_ARCH.EXT`, `manifest.json`, and `SHA256SUMS`.
New maintainer builds display `dockdock v1.5.0`; machine-readable snapshot and
manifest versions remain `1.5.0`. The already-published v1.0.0 assets retain
their original `dockdock_1.0.0_...` names and legacy version output; they are
not renamed or replaced. The v1.5.0 release includes the six archives plus
`install.py`, `install.ps1`, `install.sh`, `release.py`, `install-online.py`,
`install-online.ps1`, `LICENSE`, `manifest.json`, and `SHA256SUMS`.
The initial local `SHA256SUMS` covers the archives and manifest. After adding
the helpers and license to the bundle, refresh it before publication:

```sh
python3 scripts/release.py --refresh-checksums --out dist/v1.5.0
```

The published checksum list must cover every shipped file except itself,
including the helpers. The manifest records binary hashes,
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
## Shell reference

- [PowerShell environment variables and User/Process scopes](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_environment_variables)
- [PowerShell command lookup and the call operator](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_command_precedence)
- [Zsh startup files and ZDOTDIR](https://zsh.sourceforge.io/Doc/Release/Files.html)
- [Fish persistent path configuration](https://fishshell.com/docs/current/cmds/fish_add_path.html)
