# Download, review, run. Windows PowerShell 5.1+; no policy bypass or admin.
<#
.SYNOPSIS
Install a verified same-release dockdock binary into a per-user bin directory.
.DESCRIPTION
Windows PowerShell 5.1+ on Windows. Download this script to a file, review it,
then execute normally. Requires HTTPS access and policy permitting scripts.
Never installs Docker, modifies Machine PATH, or bypasses execution policy.
.PARAMETER Version
Exact vX.Y.Z tag; omitted means resolve latest stable once.
.PARAMETER BinDir
Defaults to LOCALAPPDATA\dockdock\bin. Links/junctions are refused by the helper.
.PARAMETER Architecture
amd64 or arm64; otherwise detect OS architecture, not process bitness.
.PARAMETER Force
Explicitly replace an existing regular executable via the offline installer.
.PARAMETER AddToUserPath
Persistent User PATH is enabled by default. -AddToUserPath:$false opts out.
Completely restart the terminal host after registration.
.PARAMETER NoPath
Do not register User PATH. Overrides AddToUserPath, including explicit true.
.EXAMPLE
.\install-online.ps1 -Version v1.0.0
.EXAMPLE
.\install-online.ps1 -Force -AddToUserPath
#>
[CmdletBinding()]
param(
    [string]$Version,
    [string]$BinDir = (Join-Path $env:LOCALAPPDATA 'dockdock\bin'),
    [string]$Architecture,
    [switch]$Force,
    [switch]$AddToUserPath = $true,
    [switch]$NoPath
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Get-OnlineArchitecture([string]$Override) {
    if ($Override) {
        if ($Override -cnotin @('amd64','arm64')) { throw 'Architecture must be amd64 or arm64.' }
        return $Override
    }
    # WOW64 process bitness is not OS architecture; ARM64 emulation also sets this.
    $native = $env:PROCESSOR_ARCHITEW6432
    if (-not $native) { $native = $env:PROCESSOR_ARCHITECTURE }
    switch ($native) {
        'AMD64' { return 'amd64' }
        'ARM64' { return 'arm64' }
        default { throw 'Cannot identify supported OS architecture. Check Settings > System > About; supply -Architecture amd64 or arm64.' }
    }
}

function Test-OnlineUrl([string]$Url) {
    $uri = [Uri]$Url
    if (-not $uri.IsAbsoluteUri -or $uri.Scheme -cne 'https' -or -not $uri.IsDefaultPort -or $uri.UserInfo -or $uri.Fragment) { throw 'Untrusted download URL.' }
    $allowed = ($Url.StartsWith('https://api.github.com/repos/Agilbay04/dockdock/releases/', [StringComparison]::Ordinal) -or
        $Url.StartsWith('https://github.com/Agilbay04/dockdock/releases/download/', [StringComparison]::Ordinal) -or
        ($uri.Host -ceq 'release-assets.githubusercontent.com' -and $uri.AbsolutePath.StartsWith('/github-production-release-asset/', [StringComparison]::Ordinal)))
    if (-not $allowed) { throw 'Untrusted download host/path.' }
}

function Receive-OnlineBytes([string]$Url, [int]$Limit) {
    # Explicit redirect handling validates every hop BEFORE sending a request.
    for ($hop = 0; $hop -le 5; $hop++) {
        Test-OnlineUrl $Url
        $request = [Net.HttpWebRequest]::Create($Url)
        $request.AllowAutoRedirect = $false
        $request.Timeout = 30000
        $request.ReadWriteTimeout = 30000
        $request.UserAgent = 'dockdock-installer'
        $request.UseDefaultCredentials = $false
        $request.Credentials = $null
        $response = $request.GetResponse()
        try {
            $status = [int]$response.StatusCode
            if ($status -in @(301,302,303,307,308)) {
                $Url = ([Uri]::new([Uri]$Url, $response.Headers['Location'])).AbsoluteUri
                continue
            }
            if ($status -ne 200 -or $response.ContentLength -gt $Limit) { throw 'HTTP failure or oversized download.' }
            $inputStream = $response.GetResponseStream()
            $outputStream = [IO.MemoryStream]::new()
            try {
                $buffer = New-Object byte[] 65536
                while (($count = $inputStream.Read($buffer, 0, $buffer.Length)) -gt 0) {
                    if ($outputStream.Length + $count -gt $Limit) { throw 'Download exceeds size bound.' }
                    $outputStream.Write($buffer, 0, $count)
                }
                return ,$outputStream.ToArray()
            } finally { $inputStream.Dispose(); $outputStream.Dispose() }
        } finally { $response.Dispose() }
    }
    throw 'Too many redirects.'
}

function Get-OnlineHash([byte[]]$Bytes) {
    $hasher = [Security.Cryptography.SHA256]::Create()
    try { return [BitConverter]::ToString($hasher.ComputeHash($Bytes)).Replace('-', '').ToLowerInvariant() }
    finally { $hasher.Dispose() }
}

function Convert-OnlineJson([byte[]]$Bytes) {
    $text = [Text.UTF8Encoding]::new($false, $true).GetString($Bytes)
    # ConvertFrom-Json alone accepts duplicate fields. Track keys per object,
    # including nested objects, before invoking the platform JSON parser.
    $stack = [Collections.Generic.Stack[object]]::new()
    $tokens = [regex]::Matches($text, '"(?:[^"\\]|\\.)*"|[{}\[\]:,]|[^\s{}\[\]:,]+')
    for ($i = 0; $i -lt $tokens.Count; $i++) {
        $token = $tokens[$i].Value
        if ($token -ceq '{') { $stack.Push([Collections.Generic.HashSet[string]]::new([StringComparer]::OrdinalIgnoreCase)) }
        elseif ($token -ceq '}') { if ($stack.Count -eq 0) { throw 'Malformed JSON.' }; $null = $stack.Pop() }
        elseif ($token.StartsWith('"') -and $i + 1 -lt $tokens.Count -and $tokens[$i+1].Value -ceq ':') {
            $key = ConvertFrom-Json ('[' + $token + ']')
            if ($stack.Count -eq 0 -or -not $stack.Peek().Add([string]$key)) { throw 'Duplicate JSON field.' }
        }
    }
    if ($stack.Count -ne 0) { throw 'Malformed JSON.' }
    return ConvertFrom-Json -InputObject $text
}

function New-OnlineWorkspace {
    $path = Join-Path ([IO.Path]::GetTempPath()) ('dockdock-online-' + [Guid]::NewGuid().ToString('N'))
    $acl = [Security.AccessControl.DirectorySecurity]::new()
    $acl.SetAccessRuleProtection($true, $false)
    $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User
    $rule = [Security.AccessControl.FileSystemAccessRule]::new($sid, 'FullControl', 'ContainerInherit,ObjectInherit', 'None', 'Allow')
    $acl.AddAccessRule($rule)
    if ($PSVersionTable.PSVersion.Major -le 5) {
        [IO.Directory]::CreateDirectory($path, $acl) | Out-Null
    } else {
        [IO.FileSystemAclExtensions]::Create([IO.DirectoryInfo]::new($path), $acl) | Out-Null
    }
    return $path
}

function Show-OnlineWelcome([string]$Target, [scriptblock]$Writer = { param($Message) Write-Output $Message }) {
    # Trusted, fixed bounded text. Never reopen the promoted target for branding;
    # works with legacy binaries lacking --about and cannot run replacement bytes.
    $savedExit = $global:LASTEXITCODE
    try { & $Writer 'Welcome to dockdock. Installation verified; Docker is configured separately.' }
    catch { } finally { $global:LASTEXITCODE = $savedExit }
}

function Get-OnlineReleaseMetadata($metadata, [string]$Version) {
    # Pure validation; kept separate so malformed JSON types are testable without Windows I/O.
    $semver = '\Av(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\z'
    $artifactLimit = 129MB
    $tag = $metadata.tag_name
    if ($tag -isnot [string] -or $tag -cnotmatch $semver -or ($Version -and $tag -cne $Version) -or
        $metadata.draft -isnot [bool] -or $metadata.draft -ne $false -or
        $metadata.prerelease -isnot [bool] -or $metadata.prerelease -ne $false -or
        $metadata.assets -isnot [array]) { throw 'Release tag/status mismatch.' }
    $base = "https://github.com/Agilbay04/dockdock/releases/download/$tag/"
    $assets = [Collections.Generic.Dictionary[string,string]]::new([StringComparer]::Ordinal)
    foreach ($asset in $metadata.assets) {
        $name = [string]$asset.name
        if ($asset.name -isnot [string] -or $asset.browser_download_url -isnot [string] -or
            $name -cnotmatch '\A[A-Za-z0-9][A-Za-z0-9_.-]*\z' -or $assets.ContainsKey($name) -or
            ($asset.size -isnot [int] -and $asset.size -isnot [long]) -or
            $asset.browser_download_url -cne ($base + $name) -or $asset.size -le 0 -or $asset.size -gt $artifactLimit) { throw 'Invalid/duplicate/unpinned release asset.' }
        $assets.Add($name, $asset.browser_download_url)
    }
    foreach ($required in @('SHA256SUMS','manifest.json','install.ps1')) {
        if (-not $assets.ContainsKey($required)) { throw "Missing required release asset: $required." }
    }
    return [pscustomobject]@{ Tag = $tag; Assets = $assets }
}

function Assert-OnlineBinDir([string]$Directory) {
    # Pinned legacy offline helpers may not reject PATH separators themselves.
    if (-not $Directory -or $Directory.Contains(';') -or @($Directory.ToCharArray() | Where-Object { [char]::IsControl($_) }).Count -gt 0) {
        throw 'BinDir cannot be represented safely in User PATH (semicolon/control character).'
    }
}

function Invoke-OnlineInstall {
    [CmdletBinding()]
    param([string]$Version, [string]$BinDir, [string]$Architecture,
          [switch]$Force, [switch]$AddToUserPath = $true, [switch]$NoPath,
          [scriptblock]$Fetch = { param($Url,$Limit) Receive-OnlineBytes $Url $Limit })
    if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) { throw 'Windows required.' }
    Assert-OnlineBinDir $BinDir
    $semver = '\Av(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\z'
    if ($Version -and $Version -cnotmatch $semver) { throw 'Version must be exactly vX.Y.Z.' }
    $arch = Get-OnlineArchitecture $Architecture
    $small = 2MB
    $artifactLimit = 129MB
    function Read-Bytes([string]$Url, [int]$Limit) {
        Test-OnlineUrl $Url
        [byte[]]$data = & $Fetch $Url $Limit
        if ($data.Length -gt $Limit) { throw 'Download exceeds bound.' }
        return ,$data
    }
    $endpoint = 'latest'
    if ($Version) { $endpoint = 'tags/' + $Version }
    $metadata = Convert-OnlineJson (Read-Bytes "https://api.github.com/repos/Agilbay04/dockdock/releases/$endpoint" $small)
    $release = Get-OnlineReleaseMetadata $metadata $Version
    $tag = $release.Tag
    $assets = $release.Assets
    if (-not $assets.ContainsKey('SHA256SUMS')) { throw 'Checksum list missing.' }
    $sums = [Collections.Generic.Dictionary[string,string]]::new([StringComparer]::Ordinal)
    $sumText = [Text.UTF8Encoding]::new($false,$true).GetString((Read-Bytes $assets['SHA256SUMS'] $small))
    $lines = $sumText -split "`n"
    if ($lines[-1] -ceq '') { $lines = $lines[0..($lines.Length-2)] }
    foreach ($line in $lines) {
        $line = $line.TrimEnd("`r")
        if ($line -cnotmatch '\A([a-fA-F0-9]{64})  ([A-Za-z0-9][A-Za-z0-9_.-]*)\z') { throw 'Malformed checksum entry.' }
        $name = $Matches[2]; $hash = $Matches[1].ToLowerInvariant()
        if ($sums.ContainsKey($name)) { throw 'Duplicate checksum entry.' }
        $sums.Add($name,$hash)
    }
    foreach ($required in @('manifest.json','install.ps1')) {
        if (-not $sums.ContainsKey($required)) { throw "Missing checksum for required release asset: $required." }
    }
    function Read-Verified([string]$Name, [int]$Limit) {
        if (-not $assets.ContainsKey($Name)) { throw "Missing required release asset: $Name." }
        if (-not $sums.ContainsKey($Name)) { throw "Missing checksum for required release asset: $Name." }
        $data = Read-Bytes $assets[$Name] $Limit
        if ((Get-OnlineHash $data) -cne $sums[$Name]) { throw 'SHA256 mismatch; nothing installed.' }
        return ,$data
    }
    $manifest = Convert-OnlineJson (Read-Verified 'manifest.json' $small)
    if ($manifest.product -cne 'dockdock' -or $manifest.version -cne $tag.Substring(1)) { throw 'Manifest product/version mismatch.' }
    $records = @($manifest.artifacts | Where-Object { $_.os -ceq 'windows' -and $_.arch -ceq $arch })
    if ($records.Count -ne 1) { throw 'Expected one exact OS/CPU artifact.' }
    $name = [string]$records[0].file
    $suffix = "_windows_$arch.zip"
    if ($name -cnotin @("dockdock_$tag$suffix", ('dockdock_' + $tag.Substring(1) + $suffix))) { throw 'Archive filename/hash mismatch.' }
    if (-not $assets.ContainsKey($name)) { throw "Missing required release asset: $name." }
    if (-not $sums.ContainsKey($name)) { throw "Missing checksum for required release asset: $name." }
    if ($records[0].sha256 -cne $sums[$name]) { throw 'Archive filename/hash mismatch.' }
    $workspace = New-OnlineWorkspace
    try {
        # Verify every helper BEFORE executing it. Offline installer retains its
        # snapshot-bound checksum, ZIP, junction and atomic/non-clobber guards.
        $helper = Join-Path $workspace 'install.ps1'
        [IO.File]::WriteAllBytes($helper, (Read-Verified 'install.ps1' $small))
        $archive = Join-Path $workspace $name
        [IO.File]::WriteAllBytes($archive, (Read-Verified $name $artifactLimit))
        & $helper -Source $archive -BinDir $BinDir -Sha256 $sums[$name] -Force:$Force -AddToUserPath:($AddToUserPath -and -not $NoPath)
        $global:LASTEXITCODE = 0
        # The verified helper owns success/branding/PATH output, including partial failures.
    } finally { Remove-Item -LiteralPath $workspace -Recurse -Force }
}

# Dot-sourcing loads functions for deterministic tests only; no transport or install.
if ($MyInvocation.InvocationName -ne '.') {
    try { Invoke-OnlineInstall -Version $Version -BinDir $BinDir -Architecture $Architecture -Force:$Force -AddToUserPath:$AddToUserPath -NoPath:$NoPath }
    catch { throw "Online installation failed: $($_.Exception.Message) The binary may already be installed if the helper failed during PATH registration. No automatic rollback was attempted; inspect the full-path binary and User PATH before retrying. No security-policy changes were made." }
}
