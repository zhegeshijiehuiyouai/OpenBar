$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [Console]::OutputEncoding
$fixtureRoot = Join-Path ([IO.Path]::GetTempPath()) ('openbar-workflow-' + [guid]::NewGuid())
$seed = Join-Path $fixtureRoot 'seed'
$repo = Join-Path $fixtureRoot 'repo'
$remote = Join-Path $fixtureRoot 'upstream.git'
$runner = Join-Path $fixtureRoot 'run.ps1'
$source = Join-Path $PSScriptRoot 'personal-workflow.ps1'
$gitExecutable = (Get-Command git -CommandType Application | Select-Object -First 1).Source

function Git {
    param([string]$Directory, [Parameter(ValueFromRemainingArguments)][string[]]$Arguments)
    $result = & $gitExecutable -C $Directory @Arguments 2>&1
    if ($LASTEXITCODE -ne 0) { throw "git $($Arguments -join ' '): $result" }
    return $result
}

function Assert {
    param([bool]$Condition, [string]$Message)
    if (-not $Condition) { throw $Message }
}

function Commit {
    param([string]$Directory, [string]$Message)
    Git $Directory add . | Out-Null
    Git $Directory commit -m $Message | Out-Null
}

function Run-Workflow {
    param([bool]$Sync = $false, [string]$FetchFrom = $remote)
    $arguments = @('-NoProfile', '-File', $runner, '-Script', (Join-Path $repo 'tools/personal-workflow.ps1'), '-Remote', $FetchFrom)
    if ($Sync) { $arguments += '-Sync' }
    $result = & pwsh @arguments 2>&1
    return @{ Code = $LASTEXITCODE; Output = ($result -join "`n") }
}

New-Item -ItemType Directory -Path $seed, $repo | Out-Null
try {
    # Substitute only fetch's transport; URL validation and all Git state changes stay real.
    @'
param([string]$Script, [string]$Remote, [switch]$Sync)
$gitExe = (Get-Command git -CommandType Application | Select-Object -First 1).Source
function git {
    if ($args.Count -eq 4 -and $args[2] -eq 'fetch' -and $args[3] -eq 'upstream') {
        & $gitExe -C $args[1] fetch $Remote 'refs/heads/main:refs/remotes/upstream/main'
    } else {
        & $gitExe @args
    }
}
& $Script -Sync:$Sync
exit $LASTEXITCODE
'@ | Set-Content -LiteralPath $runner -Encoding utf8
    Git $seed init -b main | Out-Null
    Git $seed config user.name 'Workflow test'
    Git $seed config user.email 'workflow@example.invalid'
    Git $seed config commit.gpgsign false
    New-Item -ItemType Directory -Path (Join-Path $seed 'tools') | Out-Null
    Copy-Item -LiteralPath $source -Destination (Join-Path $seed 'tools/personal-workflow.ps1')
    Set-Content -LiteralPath (Join-Path $seed 'shared.txt') -Value 'base' -Encoding utf8
    Commit $seed 'base'
    Git $fixtureRoot clone --bare $seed $remote | Out-Null
    Git $fixtureRoot clone $remote $repo | Out-Null
    Git $repo config user.name 'Workflow test'
    Git $repo config user.email 'workflow@example.invalid'
    Git $repo config commit.gpgsign false
    Git $repo remote add upstream 'https://github.com/margbug01/OpenBar.git'
    Git $repo switch -c personal | Out-Null
    Set-Content -LiteralPath (Join-Path $repo 'personal.txt') -Value 'personal' -Encoding utf8
    Commit $repo 'personal customization'
    Git $seed remote add fixture $remote
    Set-Content -LiteralPath (Join-Path $seed 'upstream.txt') -Value 'upstream' -Encoding utf8
    Commit $seed 'upstream addition'
    Git $seed push fixture main | Out-Null
    $before = Git $repo rev-parse HEAD
    $run = Run-Workflow
    Assert ($run.Code -ne 0) "Check must reject outdated personal. Output: $($run.Output)"
    Assert ((Git $repo rev-parse HEAD) -eq $before) 'Check unexpectedly merged.'
    $run = Run-Workflow $true
    Assert ($run.Code -eq 0) $run.Output
    Assert ((Git $repo branch --show-current) -eq 'personal') 'Sync must finish on personal.'
    Assert ((Git $repo rev-parse main) -eq (Git $seed rev-parse main)) 'main must mirror upstream.'
    Assert ((Test-Path (Join-Path $repo 'personal.txt')) -and (Test-Path (Join-Path $repo 'upstream.txt'))) 'Merge lost a side.'
    $before = Git $repo rev-parse HEAD
    $run = Run-Workflow $true
    Assert ($run.Code -eq 0) $run.Output
    Assert ((Git $repo rev-parse HEAD) -eq $before) 'Repeated sync created a commit.'
    Write-Host 'PASS: check-only, automatic merge, personal preservation, repeat sync'

    Set-Content -LiteralPath (Join-Path $repo 'dirty.txt') -Value 'keep me' -Encoding utf8
    $run = Run-Workflow $true
    Assert ($run.Code -ne 0) 'Dirty sync must fail.'
    Assert ((Get-Content (Join-Path $repo 'dirty.txt')) -eq 'keep me') 'Dirty file changed.'
    Assert ((Git $repo rev-parse HEAD) -eq $before) 'Dirty sync moved HEAD.'
    Remove-Item -LiteralPath (Join-Path $repo 'dirty.txt')
    $run = Run-Workflow $false (Join-Path $fixtureRoot 'missing.git')
    Assert ($run.Code -ne 0) 'Failed fetch must fail even with a current cached reference.'
    Write-Host 'PASS: dirty tree preservation, fetch failure'

    Set-Content -LiteralPath (Join-Path $repo 'shared.txt') -Value 'personal conflict' -Encoding utf8
    Commit $repo 'personal conflict'
    Set-Content -LiteralPath (Join-Path $seed 'shared.txt') -Value 'upstream conflict' -Encoding utf8
    Set-Content -LiteralPath (Join-Path $seed 'automatic.txt') -Value 'automatic' -Encoding utf8
    Commit $seed 'upstream conflict and independent file'
    Git $seed push fixture main | Out-Null
    $before = Git $repo rev-parse HEAD
    $run = Run-Workflow $true
    Assert ($run.Code -ne 0) 'Conflicting sync must stop.'
    Assert ((Git $repo branch --show-current) -eq 'personal') 'Conflict left wrong branch.'
    Assert ((Git $repo rev-parse HEAD) -eq $before) 'Conflict created a commit.'
    Assert (Test-Path (Join-Path $repo '.git/MERGE_HEAD')) 'Pending merge was not preserved.'
    Assert ((Git $repo diff --name-only --diff-filter=U) -eq 'shared.txt') 'Conflict file was not preserved.'
    Assert ((Git $repo diff --cached --name-only) -contains 'automatic.txt') 'Automatic merge was not staged.'
    Assert ($run.Output.Contains('shared.txt')) 'Conflict report must list its file.'
    Set-Content -LiteralPath (Join-Path $repo 'shared.txt') -Value 'owner decision' -Encoding utf8
    Git $repo add shared.txt | Out-Null
    $run = Run-Workflow
    Assert ($run.Code -eq 0) $run.Output
    Assert (Test-Path (Join-Path $repo '.git/MERGE_HEAD')) 'Check committed the pending merge.'
    Git $repo commit -m 'owner resolved merge' | Out-Null
    $run = Run-Workflow
    Assert ($run.Code -eq 0) $run.Output
    Write-Host 'PASS: conflict pause, staged automatic files, owner resolution, pending-merge check'
} finally {
    $resolvedFixture = [IO.Path]::GetFullPath($fixtureRoot)
    $tempPrefix = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd([char]92, [char]47) + [IO.Path]::DirectorySeparatorChar
    if (-not $resolvedFixture.StartsWith($tempPrefix, [StringComparison]::OrdinalIgnoreCase) -or
        (Split-Path -Leaf $resolvedFixture) -notmatch '^openbar-workflow-[0-9a-f-]{36}$') {
        throw "Refusing to clean unexpected fixture path: $resolvedFixture"
    }
    Remove-Item -LiteralPath $resolvedFixture -Recurse -Force
}
