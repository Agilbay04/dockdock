# Native Windows CI smoke; never installs into the real user bin or edits PATH.
[CmdletBinding()]
param([Parameter(Mandatory = $true)][string]$Binary)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) { throw 'Native Windows required.' }
$installer = Join-Path $PSScriptRoot 'install.ps1'
$tempDir = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$fixtureName = 'dockdock-smoke-' + [Guid]::NewGuid().ToString('N')
$root = Join-Path $tempDir $fixtureName
$rootCreated = $false
$bin = Join-Path $root 'child\nested\bin'
$sessionPath = $env:Path
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$junctions = [Collections.Generic.List[string]]::new()
function Invoke-Installer([string]$Source, [bool]$Replace = $false, [string]$Digest = '') {
    & $installer -AddToUserPath:$false -Source $Source -BinDir $bin -Force:$Replace -Sha256 $Digest
}
function Assert-Rejected([scriptblock]$Action, [string]$Message = '') {
    $rejected = $false
    try { & $Action } catch {
        if ($Message -and $_.Exception.Message -notlike ('*' + $Message + '*')) { throw }
        $rejected = $true
    }
    if (-not $rejected) { throw 'Expected installer rejection.' }
}
function New-TestJunction([string]$Link, [string]$Destination) {
    # Directory junctions do not require Developer Mode/file-symlink privileges.
    # Missing native tooling or failed creation is a failure, not a silent skip.
    $cmd = Join-Path $env:SystemRoot 'System32\cmd.exe'
    if (-not (Test-Path -LiteralPath $cmd -PathType Leaf)) { throw 'Junction coverage requires native cmd.exe / mklink.' }
    & $cmd /d /c "mklink /J `"$Link`" `"$Destination`"" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Junction fixture creation failed; reparse protection was not tested.' }
    $junctions.Add($Link)
    if (-not ((Get-Item -LiteralPath $Link -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Junction fixture is not a reparse point.' }
}
try {
    if (Test-Path -LiteralPath $root) { throw 'Fixture path unexpectedly exists.' }
    [IO.Directory]::CreateDirectory($root) | Out-Null
    $rootCreated = $true
    # Reproduce hidden AppData ancestors without modifying the actual profile.
    [IO.File]::SetAttributes($root, ([IO.File]::GetAttributes($root) -bor [IO.FileAttributes]::Hidden))
    if (-not (Test-Path -LiteralPath $root -PathType Container)) { throw 'Test-Path missed hidden fixture ancestor.' }
    if (-not ([IO.File]::GetAttributes($root) -band [IO.FileAttributes]::Hidden)) { throw 'Fixture ancestor is not hidden.' }
    $hash = (Get-FileHash -LiteralPath $Binary -Algorithm SHA256).Hash
    $trusted = Join-Path $root 'trusted.exe'
    [IO.File]::Copy($Binary, $trusted)
    [IO.File]::SetAttributes($trusted, ([IO.File]::GetAttributes($trusted) -bor [IO.FileAttributes]::Hidden))
    if (-not (Test-Path -LiteralPath $trusted -PathType Leaf)) { throw 'Test-Path missed hidden source.' }
    Assert-Rejected { Invoke-Installer $trusted $false ('0' * 64) } 'SHA256 mismatch'
    if (Test-Path -LiteralPath (Join-Path $bin 'dockdock.exe')) { throw 'Checksum rejection installed a binary.' }
    Invoke-Installer $trusted $false $hash
    $target = Join-Path $bin 'dockdock.exe'
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $hash) { throw 'Installed hash mismatch.' }
    $env:Path = $bin # Child app --version must not depend on Docker or another bin.
    $version = (& dockdock --version | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $version -cnotmatch '^dockdock v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') { throw 'Command lookup/version failed.' }
    $env:Path = $sessionPath
    # Existing hidden targets must remain visible to overwrite/metadata guards.
    [IO.File]::SetAttributes($target, ([IO.File]::GetAttributes($target) -bor [IO.FileAttributes]::Hidden))
    if (-not (Test-Path -LiteralPath $target -PathType Leaf)) { throw 'Test-Path missed hidden target.' }
    Assert-Rejected { Invoke-Installer $trusted } 'Target exists'
    Invoke-Installer $trusted $true $hash
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $hash) { throw 'Hidden-target replacement hash mismatch.' }
    $broken = Join-Path $root 'broken.exe'
    [IO.File]::WriteAllBytes($broken, [byte[]](0, 1, 2, 3))
    Assert-Rejected { Invoke-Installer $broken $true }
    if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $hash) { throw 'Failed upgrade damaged installation.' }
    Add-Type -AssemblyName System.IO.Compression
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
    $outside = Join-Path $root 'junction-destination'
    [IO.Directory]::CreateDirectory($outside) | Out-Null
    $linkedParent = Join-Path $root 'linked-parent'
    New-TestJunction $linkedParent $outside
    Assert-Rejected { & $installer -AddToUserPath:$false -Source $trusted -BinDir (Join-Path $linkedParent 'nested\bin') -Force } 'BinDir must not contain links/junctions'
    if (Test-Path -LiteralPath (Join-Path $outside 'nested')) { throw 'Junction ancestor rejection wrote into destination.' }
    $targetBin = Join-Path $root 'junction-target-bin'
    [IO.Directory]::CreateDirectory($targetBin) | Out-Null
    New-TestJunction (Join-Path $targetBin 'dockdock.exe') $outside
    Assert-Rejected { & $installer -AddToUserPath:$false -Source $trusted -BinDir $targetBin -Force } 'Refusing non-file/link target'
    Assert-Rejected { & $installer -AddToUserPath:$false -Source $linkedParent -BinDir $targetBin -Force } 'Source must be a regular local file'
    if (@(Get-ChildItem -LiteralPath $outside -Force).Count -ne 0) { throw 'Reparse rejection changed junction destination.' }
    if ([Environment]::GetEnvironmentVariable('Path', 'User') -cne $userPath) { throw 'Persistent user PATH changed.' }
    if (@(Get-ChildItem -LiteralPath $bin -Filter '.dockdock-*' -Force).Count -ne 0) { throw 'Staging files leaked.' }
    Write-Output 'Native Windows installer smoke passed (hidden ancestor/source/target and junction rejection); application security suite remains a separate gate.'
} finally {
    $env:Path = $sessionPath
    # Remove only our junctions non-recursively before deleting the owned fixture.
    foreach ($junction in $junctions) { [IO.Directory]::Delete($junction) }
    if ([IO.Path]::GetDirectoryName($root) -ine $tempDir.TrimEnd('\', '/') -or [IO.Path]::GetFileName($root) -cne $fixtureName) { throw 'Unsafe fixture cleanup path.' }
    if ($rootCreated -and (Test-Path -LiteralPath $root)) {
        if ((Get-Item -LiteralPath $root -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Refusing recursive cleanup of redirected fixture root.' }
        Remove-Item -LiteralPath $root -Recurse -Force
    }
}
