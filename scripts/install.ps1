# Offline installer. Requires Windows PowerShell 5.1+ / PowerShell on Windows.
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Source,
    [string]$BinDir = (Join-Path $env:LOCALAPPDATA 'dockdock\bin'),
    [string]$Sha256,
    [switch]$Force,
    [switch]$AddToUserPath
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) { throw 'This installer requires Windows.' }
# Include hidden files/directories in metadata checks (for example AppData).
# Force on metadata reads does not bypass permissions or reparse-point guards.
$sourceItem = Get-Item -Force -LiteralPath $Source
if ($sourceItem -isnot [IO.FileInfo] -or $sourceItem.PSIsContainer -or ($sourceItem.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Source must be a regular local file, not a link.' }
if ($Sha256) {
    if ($Sha256 -cnotmatch '^[A-Fa-f0-9]{64}$') { throw 'Sha256 must be exactly 64 hex characters.' }
}
$BinDir = [IO.Path]::GetFullPath($BinDir)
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
    Write-Output "Installed $versionOutput`: $target"
} finally {
    if ($null -ne $archive) { $archive.Dispose() }
    if ($null -ne $artifact) { $artifact.Dispose() }
    if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Force }
}
if ($AddToUserPath) {
    $oldPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    $parts = @($oldPath -split ';' | Where-Object { $_ })
    if ($parts -notcontains $BinDir) {
        $newPath = (@($parts) + @($BinDir)) -join ';'
        [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
        if ([Environment]::GetEnvironmentVariable('Path', 'User') -cne $newPath) { throw 'User PATH read-back failed.' }
    }
    Write-Output 'User PATH updated by explicit request. Open a new terminal, then run dockdock --version.'
} else {
    Write-Output 'PATH was not edited. For this PowerShell session only:'
    Write-Output ('$env:Path = ' + "'" + $BinDir.Replace("'", "''") + ";' + " + '$env:Path')
    Write-Output 'Alternatively rerun with -Force -AddToUserPath to opt into persistent user PATH.'
}
Write-Output 'Docker was not installed/started. No Docker data or configuration was modified.'
