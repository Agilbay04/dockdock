# Offline installer. Requires Windows PowerShell 5.1+ / PowerShell on Windows.
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Source,
    [string]$BinDir = (Join-Path $env:LOCALAPPDATA 'dockdock\bin'),
    [string]$Sha256,
    [switch]$Force,
    [switch]$AddToUserPath = $true,
    [switch]$NoPath
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
function Get-DockdockUserPath([AllowNull()][string]$OldPath, [string]$Directory) {
    if (-not $Directory -or $Directory.Contains(';') -or @($Directory.ToCharArray() | Where-Object { [char]::IsControl($_) }).Count -gt 0) {
        throw 'BinDir cannot be represented safely in User PATH (semicolon/control character).'
    }
    $key = $Directory.TrimEnd([char[]]@('\', '/'))
    foreach ($entry in ($OldPath -split ';')) {
        if ([string]::Equals($entry.TrimEnd([char[]]@('\', '/')), $key, [StringComparison]::OrdinalIgnoreCase)) { return $OldPath }
    }
    if ([string]::IsNullOrEmpty($OldPath)) { return $Directory }
    # Append a new field; even trailing empty fields in the old PATH stay intact.
    return $OldPath + ';' + $Directory
}

function Register-DockdockUserPath {
    param([string]$Directory,
          [scriptblock]$ReadStore = { param($Name, $Target) [Environment]::GetEnvironmentVariable($Name, $Target) },
          [scriptblock]$WriteStore = { param($Name, $Value, $Target) [Environment]::SetEnvironmentVariable($Name, $Value, $Target) })
    $oldPath = & $ReadStore 'Path' 'User'
    $newPath = Get-DockdockUserPath $oldPath $Directory
    if ($newPath -ceq $oldPath) { return $false }
    & $WriteStore 'Path' $newPath 'User' | Out-Null
    if ((& $ReadStore 'Path' 'User') -cne $newPath) { throw 'User PATH read-back failed.' }
    return $true
}

function Complete-DockdockInstall {
    param([string]$Directory, [string]$Target, [string]$VerifiedVersion,
          [switch]$AddToUserPath = $true, [switch]$NoPath,
          [scriptblock]$ReadStore = { param($Name, $Scope) [Environment]::GetEnvironmentVariable($Name, $Scope) },
          [scriptblock]$WriteStore = { param($Name, $Value, $Scope) [Environment]::SetEnvironmentVariable($Name, $Value, $Scope) })
    if ($AddToUserPath -and -not $NoPath) {
        try { $changed = Register-DockdockUserPath $Directory -ReadStore $ReadStore -WriteStore $WriteStore }
        catch { throw "Binary installed at '$Target', but User PATH registration failed: $($_.Exception.Message) The binary was not rolled back. Verify by full path; inspect User PATH before retrying. Completely restart the terminal host after repairing PATH." }
        $pathStatus = 'User PATH already contains the install directory.'
        if ($changed) { $pathStatus = 'User PATH updated.' }
    } else { $pathStatus = 'PATH unchanged (opt-out).' }
    # Canonical buildinfo.Logo; trusted text, never execute the promoted target.
    Write-Output (@(
        '##                    ##                            ',
        '##########    ##########                            ',
        '  ##++++==####@@@@@@##                              ',
        '    ##++++========##                                ',
        '      ############                                  ',
        '          ####                                      ',
        '          ##########################################',
        '          ##++======@@@@@@@@@@@@@@@@@@@@@@@@@@@@==##',
        '          ##++++======@@@@@@@@@@@@@@####@@@@======##',
        '          ####++++======@@@@@@@@@@@@####==========##',
        '            ##++++========@@@@@@========############',
        '            ##++++++================####........####',
        '            ####++++++============##............##  ',
        '              ####++++++++======##............####  ',
        '                ################............####    ',
        '                  ####....................####      ',
        '                    ####................####        ',
        '                        ################            '
    ) -join "`n")
    Write-Output ''
    Write-Output $VerifiedVersion
    Write-Output "Installed: $Target"
    Write-Output $pathStatus
    if ($AddToUserPath -and -not $NoPath) {
        Write-Output 'A script cannot update its parent shell. Completely restart Windows Terminal/VS Code (not just a tab), then run dockdock --version.'
    }
    Write-Output ('Verify by full path: & ' + "'" + $Target.Replace("'", "''") + "' --version")
    Write-Output 'Docker was not installed/started. No Docker data or configuration was modified.'
}

if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) { throw 'This installer requires Windows.' }
# Include hidden files/directories in metadata checks (for example AppData).
# Force on metadata reads does not bypass permissions or reparse-point guards.
$sourceItem = Get-Item -Force -LiteralPath $Source
if ($sourceItem -isnot [IO.FileInfo] -or $sourceItem.PSIsContainer -or ($sourceItem.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Source must be a regular local file, not a link.' }
if ($Sha256) {
    if ($Sha256 -cnotmatch '^[A-Fa-f0-9]{64}$') { throw 'Sha256 must be exactly 64 hex characters.' }
}
$BinDir = [IO.Path]::GetFullPath($BinDir)
# Validate before any destination writes, including when persistence is opted out.
$null = Get-DockdockUserPath '' $BinDir
$component = $BinDir
while ($component) {
    if (Test-Path -LiteralPath $component) {
        if ((Get-Item -Force -LiteralPath $component).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'BinDir must not contain links/junctions.' }
    }
    $parent = [IO.Directory]::GetParent($component)
    if ($null -eq $parent) { break }
    $component = $parent.FullName
}
[IO.Directory]::CreateDirectory($BinDir) | Out-Null
$target = Join-Path $BinDir 'dockdock.exe'
if (Test-Path -LiteralPath $target) {
    $existing = Get-Item -Force -LiteralPath $target
    if ($existing.PSIsContainer -or ($existing.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Refusing non-file/link target, even with Force.' }
    if (-not $Force) { throw 'Target exists. Inspect it, then explicitly use -Force to replace.' }
}
$stage = Join-Path $BinDir ('.dockdock-' + [Guid]::NewGuid().ToString('N') + '.exe')
$archive = $null
$artifact = $null
try {
    $limit = 128MB
    $artifactLimit = $limit + 1MB
    # One read-only/shared-read handle: no write/delete sharing. Hash and decode
    # the same bounded in-memory snapshot, never reopen the supplied pathname.
    $artifact = [IO.MemoryStream]::new()
    $sourceStream = [IO.File]::Open($sourceItem.FullName, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    try {
        if ($sourceStream.Length -gt $artifactLimit) { throw 'Artifact exceeds 129 MiB.' }
        $buffer = New-Object byte[] 65536
        while (($count = $sourceStream.Read($buffer, 0, $buffer.Length)) -gt 0) {
            if ($artifact.Length + $count -gt $artifactLimit) { throw 'Artifact exceeds 129 MiB.' }
            $artifact.Write($buffer, 0, $count)
        }
    } finally { $sourceStream.Dispose() }
    $artifact.Position = 0
    if ($Sha256) {
        $hasher = [Security.Cryptography.SHA256]::Create()
        try { $actualHash = [BitConverter]::ToString($hasher.ComputeHash($artifact)).Replace('-', '') } finally { $hasher.Dispose() }
        if ($actualHash -ine $Sha256) { throw 'SHA256 mismatch; nothing installed.' }
        $artifact.Position = 0
    }
    if ($sourceItem.Extension -ieq '.zip') {
        # Windows PowerShell 5.1 needs the core ZIP types loaded separately.
        Add-Type -AssemblyName System.IO.Compression
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        $archive = [IO.Compression.ZipArchive]::new($artifact, [IO.Compression.ZipArchiveMode]::Read, $true)
        if ($archive.Entries.Count -ne 1 -or $archive.Entries[0].FullName -cne 'dockdock.exe') { throw 'ZIP must contain only dockdock.exe at its root.' }
        $entry = $archive.Entries[0]
        $type = ($entry.ExternalAttributes -shr 16) -band 0xF000
        if (($type -ne 0 -and $type -ne 0x8000) -or $entry.Length -gt $limit) { throw 'Invalid ZIP binary type/size.' }
        $inputStream = $entry.Open()
    } elseif ($sourceItem.Extension -ieq '.exe') {
        if ($artifact.Length -gt $limit) { throw 'Binary exceeds 128 MiB.' }
        $inputStream = $artifact
    } else { throw 'Use a local .zip release archive or .exe binary (not tar.gz).' }
    try {
        $outputStream = [IO.File]::Open($stage, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
        try {
            while (($count = $inputStream.Read($buffer, 0, $buffer.Length)) -gt 0) {
                if ($outputStream.Length + $count -gt $limit) { throw 'Binary exceeds 128 MiB.' }
                $outputStream.Write($buffer, 0, $count)
            }
            $outputStream.Flush($true)
        } finally { $outputStream.Dispose() }
    } finally { $inputStream.Dispose() }
    if ((Get-Item -Force -LiteralPath $stage).Length -gt $limit) { throw 'Binary exceeds 128 MiB.' }
    # --version exits before Docker discovery. Execute only artifacts you trust.
    $versionOutput = (& $stage --version 2>&1 | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $versionOutput -cnotmatch '^dockdock v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') { throw 'Staged executable failed dockdock --version verification.' }
    if (Test-Path -LiteralPath $target) {
        if (-not $Force) { throw 'Target appeared during install; refusing overwrite.' }
        # Replace is atomic on a supported same-volume Windows filesystem; fail closed otherwise.
        # A true .NET null suppresses backup creation. Windows PowerShell binds
        # plain $null to an empty string for string arguments (an invalid path).
        [IO.File]::Replace($stage, $target, [System.Management.Automation.Language.NullString]::Value)
    } else { [IO.File]::Move($stage, $target) }
} finally {
    if ($null -ne $archive) { $archive.Dispose() }
    if ($null -ne $artifact) { $artifact.Dispose() }
    if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Force }
}
Complete-DockdockInstall -Directory $BinDir -Target $target -VerifiedVersion $versionOutput -AddToUserPath:$AddToUserPath -NoPath:$NoPath
