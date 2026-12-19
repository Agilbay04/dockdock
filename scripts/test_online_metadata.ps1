# Pure metadata validation: runs on PowerShell 5.1+ without network/install/PATH changes.
[CmdletBinding()]
param([string]$Installer = (Join-Path $PSScriptRoot 'install-online.ps1'))
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
. $Installer -BinDir ([IO.Path]::GetTempPath())
function New-Metadata {
    $names = @('SHA256SUMS','manifest.json','install.ps1')
    $assets = @($names | ForEach-Object { @{name=$_; size=32; browser_download_url="https://github.com/Agilbay04/dockdock/releases/download/v1.0.0/$_"} })
    $json = @{tag_name='v1.0.0'; draft=$false; prerelease=$false; assets=$assets} | ConvertTo-Json -Depth 8
    return Convert-OnlineJson ([Text.Encoding]::UTF8.GetBytes($json))
}
$checks = [Collections.Generic.List[string]]::new()
$valid = Get-OnlineReleaseMetadata (New-Metadata) 'v1.0.0'
if ($valid.Tag -cne 'v1.0.0' -or -not $valid.Assets.ContainsKey('SHA256SUMS')) { throw 'Valid metadata rejected/altered.' }
$checks.Add('valid metadata')
foreach ($required in @('SHA256SUMS','manifest.json','install.ps1')) {
    $meta = New-Metadata
    $meta.assets = @($meta.assets | Where-Object { $_.name -cne $required })
    $rejected = $false
    try { Get-OnlineReleaseMetadata $meta 'v1.0.0' | Out-Null } catch { $rejected = $true }
    if (-not $rejected) { throw "Missing required release asset accepted: $required" }
    $checks.Add('required asset ' + $required)
}
foreach ($field in @('draft','prerelease')) {
    foreach ($value in @(0, 1, 'false', $null, @($false))) {
        $meta = New-Metadata
        $meta.$field = $value
        $rejected = $false
        try { Get-OnlineReleaseMetadata $meta 'v1.0.0' | Out-Null } catch { $rejected = $true }
        if (-not $rejected) { throw "Coercive Boolean metadata accepted: $field" }
        $checks.Add('strict Boolean ' + $field)
    }
}
foreach ($value in @($true, $false, '32', 1.5, $null, 0, -1, 135266305)) {
    $meta = New-Metadata
    $meta.assets[0].size = $value
    $rejected = $false
    try { Get-OnlineReleaseMetadata $meta 'v1.0.0' | Out-Null } catch { $rejected = $true }
    if (-not $rejected) { throw 'Non-integral, invalid or oversized asset size accepted.' }
    $checks.Add('strict integral size')
}
foreach ($field in @('name','browser_download_url')) {
    $meta = New-Metadata
    $meta.assets[0].$field = @($meta.assets[0].$field)
    $rejected = $false
    try { Get-OnlineReleaseMetadata $meta 'v1.0.0' | Out-Null } catch { $rejected = $true }
    if (-not $rejected) { throw "Non-string asset metadata accepted: $field" }
    $checks.Add('strict string ' + $field)
}
Write-Output ('PASS: ' + $checks.Count + ' pure metadata checks; no Windows installation exercised.')
