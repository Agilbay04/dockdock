# Native Windows CI smoke; never installs into the real user bin or edits PATH.
[CmdletBinding()]
param([Parameter(Mandatory = $true)][string]$Binary)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) { throw 'Native Windows required.' }
$installer = Join-Path $PSScriptRoot 'install.ps1'
$root = Join-Path ([IO.Path]::GetTempPath()) ('dockdock-smoke-' + [Guid]::NewGuid().ToString('N'))
$bin = Join-Path $root 'bin'
$sessionPath = $env:Path
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
function Invoke-Installer([string]$Source, [bool]$Replace = $false, [string]$Digest = '') {
    & $installer -Source $Source -BinDir $bin -Force:$Replace -Sha256 $Digest
}
function Assert-Rejected([scriptblock]$Action) {
    $rejected = $false
    try { & $Action } catch { $rejected = $true }
    if (-not $rejected) { throw 'Expected installer rejection.' }
}
try {
    [IO.Directory]::CreateDirectory($root) | Out-Null
    $hash = (Get-FileHash -LiteralPath $Binary -Algorithm SHA256).Hash
    Assert-Rejected { Invoke-Installer $Binary $false ('0' * 64) }
    if (Test-Path -LiteralPath (Join-Path $bin 'dockdock.exe')) { throw 'Checksum rejection installed a binary.' }
    Invoke-Installer $Binary $false $hash
    $target = Join-Path $bin 'dockdock.exe'
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $hash) { throw 'Installed hash mismatch.' }
    $env:Path = $bin # Child app --version must not depend on Docker or another bin.
    $version = (& dockdock --version | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $version -notmatch '^dockdock \d+\.\d+\.\d+$') { throw 'Command lookup/version failed.' }
    $env:Path = $sessionPath
    Assert-Rejected { Invoke-Installer $Binary }
    $broken = Join-Path $root 'broken.exe'
    [IO.File]::WriteAllBytes($broken, [byte[]](0, 1, 2, 3))
    Assert-Rejected { Invoke-Installer $broken $true }
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $hash) { throw 'Failed upgrade damaged installation.' }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = Join-Path $root 'release.zip'
    $archive = [IO.Compression.ZipFile]::Open($zip, [IO.Compression.ZipArchiveMode]::Create)
    try { [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, $Binary, 'dockdock.exe') | Out-Null } finally { $archive.Dispose() }
    Invoke-Installer $zip $true
    $badZip = Join-Path $root 'bad.zip'
    $archive = [IO.Compression.ZipFile]::Open($badZip, [IO.Compression.ZipArchiveMode]::Create)
    try { [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, $Binary, '../dockdock.exe') | Out-Null } finally { $archive.Dispose() }
    Assert-Rejected { Invoke-Installer $badZip $true }
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $hash) { throw 'Archive rejection damaged installation.' }
    if ([Environment]::GetEnvironmentVariable('Path', 'User') -cne $userPath) { throw 'Persistent user PATH changed.' }
    if (@(Get-ChildItem -LiteralPath $bin -Filter '.dockdock-*').Count -ne 0) { throw 'Staging files leaked.' }
    Write-Output 'Native Windows installer smoke passed; application security suite remains a separate gate.'
} finally {
    $env:Path = $sessionPath
    if (Test-Path -LiteralPath $root) { Remove-Item -LiteralPath $root -Recurse -Force }
}
