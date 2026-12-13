# Portable deterministic tests: extract real installer functions, never touch registry.
[CmdletBinding()]
param()
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
function Assert($Condition, [string]$Message) { if (-not $Condition) { throw $Message } }
$offline = Join-Path $PSScriptRoot 'install.ps1'
$tokens = $null; $errors = $null
$ast = [Management.Automation.Language.Parser]::ParseFile($offline, [ref]$tokens, [ref]$errors)
Assert ($errors.Count -eq 0) 'Offline installer parse failed'
foreach ($name in @('Get-DockdockUserPath', 'Register-DockdockUserPath', 'Complete-DockdockInstall')) {
    $definition = $ast.Find({ param($node) $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -ceq $name }.GetNewClosure(), $true)
    Assert ($null -ne $definition) "Missing real installer function: $name"
    . ([scriptblock]::Create($definition.Extent.Text))
}
$bin = 'C:\Users\Fixture User\dockdock\bin'
$old = ';C:\Other;;%SDK_HOME%\bin;C:\Keep\;'
Assert ((Get-DockdockUserPath $old $bin) -ceq ($old + ';' + $bin)) 'Append must preserve exact unrelated entries and separators'
Assert ((Get-DockdockUserPath $null $bin) -ceq $bin) 'Missing User PATH must contain only bin'
Assert ((Get-DockdockUserPath '' $bin) -ceq $bin) 'Empty User PATH must contain only bin'
foreach ($existing in @($bin, $bin.ToUpperInvariant(), ($bin + '\'), ($bin + '/'))) {
    $old = 'C:\Other;;' + $existing + ';'
    Assert ((Get-DockdockUserPath $old $bin) -ceq $old) 'Equivalent entry must not duplicate or rewrite PATH'
}
foreach ($bad in @('C:\bad;entry', "C:\bad`nentry", "C:\bad`tentry", ('C:\bad' + [char]0 + 'entry'), ('C:\bad' + [char]127 + 'entry'))) {
    $rejected = $false
    try { Get-DockdockUserPath 'C:\Other' $bad | Out-Null } catch { $rejected = $_.Exception.Message -like '*cannot be represented safely in User PATH*' }
    Assert $rejected 'Unsafe PATH directory must be rejected before persistence'
}
$literal = 'C:\Fixture $() & ''quoted''\bin'
Assert ((Get-DockdockUserPath '' $literal) -ceq $literal) 'Shell metacharacters must remain literal data'
$store = @{ Value = 'C:\Other;;'; Writes = 0; Reads = 0 }
# GetNewClosure uses a dynamic module; callbacks must not depend on script-local functions.
$read = { param($Name, $Target) if ($Name -cne 'Path' -or $Target -cne 'User') { throw 'Read must target User PATH only' }; $store.Reads++; return $store.Value }.GetNewClosure()
$write = { param($Name, $Value, $Target) if ($Name -cne 'Path' -or $Target -cne 'User') { throw 'Write must target User PATH only' }; $store.Writes++; $store.Value = $Value }.GetNewClosure()
# Re-extract the actual callbacks into a detached module: reproduce the scope
# boundary seen in Windows PowerShell 5.1 without accessing any real registry.
$callbackAst = [Management.Automation.Language.Parser]::ParseFile($PSCommandPath, [ref]$tokens, [ref]$errors)
Assert ($errors.Count -eq 0) 'Callback fixture parse failed'
$callbackDefinitions = @()
foreach ($callbackName in @('$read', '$write')) {
    $assignment = $callbackAst.Find({ param($node) $node -is [Management.Automation.Language.AssignmentStatementAst] -and $node.Left.Extent.Text -ceq $callbackName }.GetNewClosure(), $true)
    Assert ($null -ne $assignment) 'Callback fixture definition missing'
    $callbackDefinitions += $assignment.Extent.Text
}
$callbackFactory = [scriptblock]::Create('param($store)' + "`n" + ($callbackDefinitions -join "`n") + "`n" + '[pscustomobject]@{ Read = $read; Write = $write }')
$detachedStore = @{ Value = 'C:\Other'; Reads = 0; Writes = 0 }
$callbacks = New-Module -ScriptBlock $callbackFactory -ArgumentList $detachedStore -ReturnResult
Assert ((& $callbacks.Read 'Path' 'User') -ceq 'C:\Other') 'Detached callback must not depend on the script Assert function'
& $callbacks.Write 'Path' 'C:\Other;C:\Fixture' 'User'
Assert ($detachedStore.Value -ceq 'C:\Other;C:\Fixture') 'Detached callback must write its injected store'
foreach ($invalid in @(@{ Name = 'Other'; Scope = 'User' }, @{ Name = 'Path'; Scope = 'Machine' })) {
    $beforeReads = $detachedStore.Reads
    $beforeWrites = $detachedStore.Writes
    $rejected = $false
    try { & $callbacks.Read $invalid.Name $invalid.Scope | Out-Null } catch { $rejected = $true }
    Assert $rejected 'Detached read must reject non-User-Path access'
    $rejected = $false
    try { & $callbacks.Write $invalid.Name 'forbidden' $invalid.Scope | Out-Null } catch { $rejected = $true }
    Assert $rejected 'Detached write must reject non-User-Path access'
    Assert ($detachedStore.Reads -eq $beforeReads -and $detachedStore.Writes -eq $beforeWrites -and $detachedStore.Value -ceq 'C:\Other;C:\Fixture') 'Rejected detached calls must leave the store unchanged'
}
$changed = Register-DockdockUserPath $bin -ReadStore $read -WriteStore $write
Assert ($changed -eq $true -and $store.Value -ceq ('C:\Other;;;' + $bin) -and $store.Writes -eq 1 -and $store.Reads -eq 2) 'Registration must persist transformed value and read back'
$changed = Register-DockdockUserPath ($bin.ToUpperInvariant() + '\') -ReadStore $read -WriteStore $write
Assert ($changed -eq $false -and $store.Writes -eq 1) 'Repeated equivalent registration must not write'
$target = $bin + '\dockdock.exe'
$output = @(Complete-DockdockInstall -Directory $bin -Target $target -VerifiedVersion 'dockdock v1.2.3' -ReadStore $read -WriteStore $write) -join "`n"
Assert ($output.Contains('dockdock v1.2.3') -and $output.Contains('Completely restart Windows Terminal/VS Code') -and $output.Contains('cannot update its parent shell')) 'Successful registration must show verified version and terminal-host restart notice'
foreach ($option in @(@{ NoPath = $true }, @{ AddToUserPath = $false }, @{ NoPath = $true; AddToUserPath = $true })) {
    $before = $store.Reads
    $output = @(Complete-DockdockInstall -Directory $bin -Target $target -VerifiedVersion 'dockdock 1.2.3' @option -ReadStore $read -WriteStore $write) -join "`n"
    Assert ($store.Reads -eq $before -and $output.Contains('PATH unchanged (opt-out)') -and $output.Contains('dockdock 1.2.3')) 'Opt-out must not touch store and remains successful'
}
foreach ($failure in @('write', 'readback', 'read')) {
    $readFailure = { param($Name, $Target) if ($failure -eq 'read') { throw 'store unavailable' }; 'C:\Other' }.GetNewClosure()
    $writeFailure = { param($Name, $Value, $Target) if ($failure -eq 'write') { throw 'access denied' } }.GetNewClosure()
    $message = ''
    try { Complete-DockdockInstall -Directory $bin -Target $target -VerifiedVersion 'dockdock v1.2.3' -ReadStore $readFailure -WriteStore $writeFailure | Out-Null } catch { $message = $_.Exception.Message }
    Assert ($message.Contains('Binary installed') -and $message.Contains($target) -and $message.Contains('User PATH registration failed') -and $message.Contains('not rolled back')) 'PATH failures must disclose installed binary and incomplete registration'
}
$parameterProbe = [scriptblock]::Create($ast.ParamBlock.Extent.Text + "`n" + 'return [bool]($AddToUserPath -and -not $NoPath)')
Assert ((& $parameterProbe -Source 'unused.exe' -BinDir 'unused') -eq $true) 'Offline PATH must default on'
Assert ((& $parameterProbe -Source 'unused.exe' -BinDir 'unused' -AddToUserPath:$false) -eq $false) 'Offline legacy explicit false must opt out'
Assert ((& $parameterProbe -Source 'unused.exe' -BinDir 'unused' -NoPath -AddToUserPath) -eq $false) 'Offline NoPath must override legacy switch'
$completion = @($ast.EndBlock.Statements | Where-Object { $_.Extent.Text -like 'Complete-DockdockInstall -*' })
Assert ($completion.Count -eq 1 -and $completion[0].Extent.StartOffset -gt $ast.Extent.Text.LastIndexOf('if (Test-Path -LiteralPath $stage)')) 'Completion must run only after verified promotion and cleanup'
Assert ($ast.Extent.Text.Contains('$null = Get-DockdockUserPath') -and $ast.Extent.Text.IndexOf('$null = Get-DockdockUserPath') -lt $ast.Extent.Text.IndexOf('[IO.Directory]::CreateDirectory($BinDir)')) 'Unsafe PATH directories must fail before creating destination'
$logoSource = [IO.File]::ReadAllText((Join-Path $PSScriptRoot '../internal/buildinfo/logo.go')).Split([string[]]@('// Banner'), [StringSplitOptions]::None)[0]
$logo = (@([regex]::Matches($logoSource, '"(?:[^"\\]|\\.)*"') | ForEach-Object { ConvertFrom-Json $_.Value }) -join '')
$output = @(Complete-DockdockInstall -Directory $bin -Target $target -VerifiedVersion 'dockdock v7.8.9' -NoPath -ReadStore $read -WriteStore $write) -join "`n"
Assert ($output.StartsWith($logo + "`n`n" + 'dockdock v7.8.9', [StringComparison]::Ordinal)) 'Success banner must preserve canonical whale and exact verified version'
$online = Join-Path $PSScriptRoot 'install-online.ps1'
$onlineAst = [Management.Automation.Language.Parser]::ParseFile($online, [ref]$tokens, [ref]$errors)
Assert ($errors.Count -eq 0) 'Online installer parse failed'
$onlineFunction = $onlineAst.Find({ param($node) $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -ceq 'Invoke-OnlineInstall' }, $true)
foreach ($paramBlock in @($onlineAst.ParamBlock, $onlineFunction.Body.ParamBlock)) {
    $probe = [scriptblock]::Create($paramBlock.Extent.Text + "`n" + 'return [bool]($AddToUserPath -and -not $NoPath)')
    Assert ((& $probe -BinDir 'unused') -eq $true) 'Online User PATH must default on at both entry points'
    Assert ((& $probe -BinDir 'unused' -AddToUserPath:$false) -eq $false) 'Online explicit false must opt out'
    Assert ((& $probe -BinDir 'unused' -NoPath -AddToUserPath) -eq $false) 'Online NoPath must win'
}
# Execute the actual helper call with a legacy-shaped in-memory helper. No I/O.
function Test-LegacyHelper {
    [CmdletBinding()]
    param([string]$Source, [string]$BinDir, [string]$Sha256, [switch]$Force, [switch]$AddToUserPath)
    return [bool]$AddToUserPath
}
$helperCall = $onlineAst.Find({ param($node) $node -is [Management.Automation.Language.CommandAst] -and $node.Extent.Text.StartsWith('& $helper -Source') }, $true)
Assert ($null -ne $helperCall) 'Missing verified helper delegation'
$probe = [scriptblock]::Create($onlineFunction.Body.ParamBlock.Extent.Text + "`n" + '$helper = ''Test-LegacyHelper''; $archive = ''unused.zip''; $name = ''fixture''; $sums = @{fixture = (''0'' * 64)}' + "`n" + $helperCall.Extent.Text)
Assert ((& $probe -BinDir 'unused') -eq $true) 'Verified legacy helper must receive default true'
Assert ((& $probe -BinDir 'unused' -NoPath) -eq $false) 'Verified legacy helper must receive effective false without new flags'
Assert ((& $probe -BinDir 'unused' -AddToUserPath:$false) -eq $false) 'Legacy helper must honor explicit false'
function Invoke-OnlineInstall {
    param($Version, $BinDir, $Architecture, [switch]$Force, [switch]$AddToUserPath, [switch]$NoPath)
    if ($script:entryFailure) { throw $script:entryFailure }
    return [bool]($AddToUserPath -and -not $NoPath)
}
$script:entryFailure = ''
$entryProbe = [scriptblock]::Create($onlineAst.ParamBlock.Extent.Text + "`n" + $onlineAst.EndBlock.Statements[-1].Extent.Text)
Assert ((& $entryProbe -BinDir 'unused') -eq $true) 'Online script must forward default on'
Assert ((& $entryProbe -BinDir 'unused' -NoPath) -eq $false) 'Online script must forward opt-out'
$script:entryFailure = 'Binary installed, but User PATH registration failed; not rolled back.'
$message = ''
try { & $entryProbe -BinDir 'unused' | Out-Null } catch { $message = $_.Exception.Message }
Assert ($message.Contains($script:entryFailure)) 'Online entry must not conceal partial success details'
$script:entryFailure = 'User PATH read-back failed.' # Published legacy helper may omit installation phase.
try { & $entryProbe -BinDir 'unused' | Out-Null } catch { $message = $_.Exception.Message }
Assert ($message.Contains('binary may already be installed') -and $message.Contains('No automatic rollback')) 'Legacy helper failure must disclose uncertain partial installation'
$welcomeCalls = @($onlineFunction.Body.FindAll({ param($node) $node -is [Management.Automation.Language.CommandAst] -and $node.GetCommandName() -ceq 'Show-OnlineWelcome' }, $true))
Assert ($welcomeCalls.Count -eq 0) 'Normal online flow must not duplicate verified offline branding'
$directoryGuard = $onlineAst.Find({ param($node) $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -ceq 'Assert-OnlineBinDir' }, $true)
Assert ($null -ne $directoryGuard) 'Online must reject PATH-inexpressible directories even with legacy helper'
. ([scriptblock]::Create($directoryGuard.Extent.Text))
foreach ($directory in @('C:\bad;entry', "C:\bad`rentry", ('C:\bad' + [char]133 + 'entry'))) {
    $rejected = $false
    try { Assert-OnlineBinDir $directory } catch { $rejected = $_.Exception.Message -like '*cannot be represented safely in User PATH*' }
    Assert $rejected 'Online unsafe directory must fail before contacting release service'
}
Assert-OnlineBinDir 'C:\Fixture $() & ''quoted''\bin'
Assert ($onlineFunction.Body.Extent.Text.IndexOf('Assert-OnlineBinDir $BinDir') -gt 0 -and $onlineFunction.Body.Extent.Text.IndexOf('Assert-OnlineBinDir $BinDir') -lt $onlineFunction.Body.Extent.Text.IndexOf('$semver =')) 'Online directory guard must precede release I/O'
Write-Output 'Portable Windows User PATH tests passed.'
