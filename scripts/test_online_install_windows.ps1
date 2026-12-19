# Deterministic fixture-only native smoke. No Pester/network/User PATH changes.
[CmdletBinding()]
param([Parameter(Mandatory=$true)][string]$Binary)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$online = Join-Path $PSScriptRoot 'install-online.ps1'
if (-not (Test-Path -LiteralPath $online)) { throw 'RED: online bootstrap missing' }
. $online
# Any accidental use of production transport must fail, never contact GitHub.
function Receive-OnlineBytes { throw 'Network forbidden in deterministic smoke.' }
function Assert($Condition, [string]$Message) { if (-not $Condition) { throw $Message } }
function Reject([scriptblock]$Action) {
    $failed = $false
    try { & $Action | Out-Null } catch { $failed = $true }
    Assert $failed 'Expected rejection'
}
$originalPath = $env:Path
$originalUserPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$originalArch = $env:PROCESSOR_ARCHITECTURE
$originalNative = $env:PROCESSOR_ARCHITEW6432
$work = Join-Path ([IO.Path]::GetTempPath()) ('dockdock-online-test-' + [Guid]::NewGuid().ToString('N'))
[IO.Directory]::CreateDirectory($work) | Out-Null
try {
    $Binary = (Resolve-Path -LiteralPath $Binary).Path
    $versionLine = (& $Binary --version | Out-String).Trim()
    Assert ($LASTEXITCODE -eq 0 -and $versionLine -cmatch '^dockdock v?(\d+\.\d+\.\d+)$') 'Fixture binary version failed'
    $tag = 'v' + $Matches[1]
    $env:PROCESSOR_ARCHITECTURE = 'x86'
    $env:PROCESSOR_ARCHITEW6432 = 'ARM64'
    Assert ((Get-OnlineArchitecture) -ceq 'arm64') 'Must use OS architecture, not process'
    $env:PROCESSOR_ARCHITEW6432 = 'AMD64'
    Assert ((Get-OnlineArchitecture) -ceq 'amd64') 'WOW64 OS selection failed'
    Reject { Get-OnlineArchitecture 'x86' }
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archivePath = Join-Path $work 'fixture.zip'
    $stream = [IO.File]::Open($archivePath, [IO.FileMode]::CreateNew)
    $zip = [IO.Compression.ZipArchive]::new($stream, [IO.Compression.ZipArchiveMode]::Create)
    try {
        $entry = $zip.CreateEntry('dockdock.exe')
        $out = $entry.Open()
        try { $bytes = [IO.File]::ReadAllBytes($Binary); $out.Write($bytes, 0, $bytes.Length) } finally { $out.Dispose() }
    } finally { $zip.Dispose(); $stream.Dispose() }
    foreach ($prefix in @($tag.Substring(1), $tag)) {
        $name = "dockdock_${prefix}_windows_amd64.zip"
        $script:files = @{}
        $script:files[$name] = [IO.File]::ReadAllBytes($archivePath)
        $script:files['install.ps1'] = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot 'install.ps1'))
        $manifest = @{ product='dockdock'; version=$tag.Substring(1); artifacts=@(@{
            os='windows'; arch='amd64'; file=$name; sha256=(Get-OnlineHash $script:files[$name]) }) }
        $script:files['manifest.json'] = [Text.Encoding]::UTF8.GetBytes(($manifest | ConvertTo-Json -Depth 8))
        $sums = ($script:files.Keys | Sort-Object | ForEach-Object { (Get-OnlineHash $script:files[$_]) + '  ' + $_ }) -join "`n"
        $script:files['SHA256SUMS'] = [Text.Encoding]::ASCII.GetBytes($sums + "`n")
        $script:meta = @{ tag_name=$tag; draft=$false; prerelease=$false; assets=@($script:files.Keys | ForEach-Object {
            @{name=$_; size=$script:files[$_].Length; browser_download_url="https://github.com/Agilbay04/dockdock/releases/download/$tag/$_"} }) }
        $script:requests = [Collections.Generic.List[string]]::new()
        $fetch = {
            param($Url, $Limit)
            $script:requests.Add($Url)
            if ($Url.StartsWith('https://api.github.com/')) { return ,([Text.Encoding]::UTF8.GetBytes(($script:meta | ConvertTo-Json -Depth 8))) }
            return ,$script:files[($Url.Split('/')[-1])]
        }
        $bin = Join-Path $work ('bin-' + $prefix)
        Invoke-OnlineInstall -AddToUserPath:$false -BinDir $bin -Architecture amd64 -Fetch $fetch
        $target = Join-Path $bin 'dockdock.exe'
        Assert (Test-Path -LiteralPath $target -PathType Leaf) 'Executable missing'
        Assert ((Get-OnlineHash ([IO.File]::ReadAllBytes($target))) -ceq (Get-OnlineHash $bytes)) 'Payload changed'
        Assert (@($script:requests | Where-Object { $_ -ceq 'https://api.github.com/repos/Agilbay04/dockdock/releases/latest' }).Count -eq 1) 'Latest must resolve exactly once'
        Assert (@($script:requests | Select-Object -Skip 1 | Where-Object { $_ -notlike "*/$tag/*" }).Count -eq 0) 'Unpinned request'
        $target = Join-Path $bin 'dockdock.exe'
        foreach ($missingName in @('SHA256SUMS','manifest.json','install.ps1',$name)) {
            $savedAssets = $script:meta.assets
            $script:meta.assets = @($savedAssets | Where-Object { $_.name -cne $missingName })
            $before = $script:requests.Count
            Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
            $expectedRequests = 1
            if ($missingName -ceq $name) { $expectedRequests = 3 }
            Assert ($script:requests.Count -eq $before + $expectedRequests) "Missing asset was not rejected before dependent downloads: $missingName"
            Assert ((Get-OnlineHash ([IO.File]::ReadAllBytes($target))) -ceq (Get-OnlineHash $bytes)) 'Missing asset changed installed bytes'
            $script:meta.assets = $savedAssets
        }
        foreach ($missingSumName in @('manifest.json','install.ps1',$name)) {
            $savedSums = $script:files['SHA256SUMS']
            $reducedSums = ($script:files.Keys | Where-Object { $_ -cne 'SHA256SUMS' -and $_ -cne $missingSumName } | Sort-Object | ForEach-Object {
                (Get-OnlineHash $script:files[$_]) + '  ' + $_
            }) -join "`n"
            $script:files['SHA256SUMS'] = [Text.Encoding]::ASCII.GetBytes($reducedSums + "`n")
            $before = $script:requests.Count
            Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
            $expectedRequests = 2
            if ($missingSumName -ceq $name) { $expectedRequests = 3 }
            Assert ($script:requests.Count -eq $before + $expectedRequests) "Missing checksum was not rejected before dependent downloads: $missingSumName"
            Assert ((Get-OnlineHash ([IO.File]::ReadAllBytes($target))) -ceq (Get-OnlineHash $bytes)) 'Missing checksum changed installed bytes'
            $script:files['SHA256SUMS'] = $savedSums
        }
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch }
        Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force
        $script:files[$name][0] = $script:files[$name][0] -bxor 1
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
        Assert ((Get-OnlineHash ([IO.File]::ReadAllBytes($target))) -ceq (Get-OnlineHash $bytes)) 'Failed upgrade changed installed bytes'
        $script:files[$name][0] = $script:files[$name][0] -bxor 1
        $saved = $script:files['SHA256SUMS']
        $script:files['SHA256SUMS'] = [Text.Encoding]::ASCII.GetBytes($sums + "`n" + ($sums.Split("`n")[0]) + "`n")
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
        $script:files['SHA256SUMS'] = $saved
        $savedHelper = $script:files['install.ps1']
        $helperMarker = Join-Path $work 'unverified-helper-executed'
        $script:files['install.ps1'] = [Text.Encoding]::UTF8.GetBytes(("[IO.File]::WriteAllText('" + $helperMarker.Replace("'", "''") + "', 'executed'); throw 'unverified helper executed'"))
        $before = $script:requests.Count
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
        Assert (-not (Test-Path -LiteralPath $helperMarker)) 'Unverified helper executed'
        Assert ($script:requests.Count -eq $before + 4) 'Helper hash must fail before archive download or execution'
        Assert ((Get-OnlineHash ([IO.File]::ReadAllBytes($target))) -ceq (Get-OnlineHash $bytes)) 'Unverified helper changed installed bytes'
        $script:files['install.ps1'] = $savedHelper
        $savedAsset = $script:meta.assets[0]
        $script:meta.assets[0] = @{ name="unsafe`n"; size=1; browser_download_url="https://github.com/Agilbay04/dockdock/releases/download/$tag/unsafe`n" }
        $before = $script:requests.Count
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
        Assert ($script:requests.Count -eq $before + 1) 'Newline asset must fail before any asset download'
        $script:meta.assets[0] = $savedAsset
        foreach ($field in @('draft','prerelease')) {
            foreach ($badValue in @(0, 1, 'false', $null, @($false))) {
                $script:meta[$field] = $badValue
                $before = $script:requests.Count
                Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
                Assert ($script:requests.Count -eq $before + 1) 'Malformed status must fail immediately after metadata retrieval'
                Assert ((Get-OnlineHash ([IO.File]::ReadAllBytes($target))) -ceq (Get-OnlineHash $bytes)) 'Malformed metadata changed installed bytes'
            }
            $script:meta[$field] = $false
        }
        $savedSize = $script:meta.assets[0].size
        foreach ($badValue in @($true, $false, '32', 1.5, $null, 0, -1, 135266305)) {
            $script:meta.assets[0].size = $badValue
            $before = $script:requests.Count
            Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
            Assert ($script:requests.Count -eq $before + 1) 'Malformed size must fail immediately after metadata retrieval'
            Assert ((Get-OnlineHash ([IO.File]::ReadAllBytes($target))) -ceq (Get-OnlineHash $bytes)) 'Malformed size changed installed bytes'
        }
        $script:meta.assets[0].size = $savedSize
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture arm64 -Fetch $fetch -Force }
        $script:meta.tag_name = $tag + "`n"
        $before = $script:requests.Count
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
        Assert ($script:requests.Count -eq $before + 1) 'Newline metadata tag must fail before any asset download'
        $script:meta.tag_name = 'v9.9.9'
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $tag -BinDir $bin -Architecture amd64 -Fetch $fetch -Force }
        $global:LASTEXITCODE = 0
        Show-OnlineWelcome -Target $target -Writer { param($Path) return $false }
        Assert ($global:LASTEXITCODE -eq 0) 'Legacy banner leaked native failure'
        Show-OnlineWelcome -Target $target -Writer { throw 'optional banner fixture failure' }
        Assert ($global:LASTEXITCODE -eq 0) 'Banner exception leaked failure'
        Show-OnlineWelcome -Target $target -Writer { param($Path) return $true }
    }
    foreach ($badVersion in @('v01.0.0', ($tag + "`n"))) {
        $script:unexpectedFetch = $false
        Reject { Invoke-OnlineInstall -AddToUserPath:$false -Version $badVersion -BinDir $work -Fetch { $script:unexpectedFetch = $true; throw 'must not fetch' } }
        Assert (-not $script:unexpectedFetch) 'Invalid version performed I/O'
    }
    Assert ($env:Path -ceq $originalPath) 'Process PATH changed'
    Assert ([Environment]::GetEnvironmentVariable('Path','User') -ceq $originalUserPath) 'User PATH changed'
    Write-Output 'Online Windows deterministic fixtures passed; not a public-network install.'
} finally {
    $env:PROCESSOR_ARCHITECTURE = $originalArch
    $env:PROCESSOR_ARCHITEW6432 = $originalNative
    $env:Path = $originalPath
    Remove-Item -LiteralPath $work -Recurse -Force
}
