param([switch]$Sync)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [Console]::OutputEncoding
$repoRoot = Split-Path -Parent $PSScriptRoot
$syncCommand = 'pwsh -NoProfile -File "{0}" -Sync' -f $PSCommandPath

function Invoke-Git {
    param([Parameter(ValueFromRemainingArguments)][string[]]$Arguments)

    & git -C $repoRoot @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "git $($Arguments -join ' ') failed with exit code $LASTEXITCODE."
    }
}

function Test-GitAncestor {
    param([string]$Ancestor, [string]$Descendant)

    & git -C $repoRoot merge-base --is-ancestor $Ancestor $Descendant
    switch ($LASTEXITCODE) {
        0 { return $true }
        1 { return $false }
        default {
            throw "git merge-base --is-ancestor $Ancestor $Descendant failed with exit code $LASTEXITCODE."
        }
    }
}

try {
    if ($Sync) {
        if (@(Invoke-Git status --porcelain --untracked-files=all).Count -ne 0) {
            throw 'Sync requires a clean working tree, including untracked files. Commit or move your changes, then retry.'
        }
    } elseif ((Invoke-Git branch --show-current) -cne 'personal') {
        throw "Work must be on branch personal. To prepare it, run: $syncCommand"
    }

    $upstreamUrl = Invoke-Git remote get-url upstream
    if ($upstreamUrl -cnotmatch '^https://github\.com/margbug01/OpenBar(?:\.git)?$') {
        throw "Unexpected upstream fetch URL '$upstreamUrl'. Expected https://github.com/margbug01/OpenBar.git."
    }
    Invoke-Git fetch upstream

    if ($Sync) {
        if (-not (Test-GitAncestor main upstream/main)) {
            throw 'Local main contains commits absent from upstream/main. Preserve those commits on personal and reconcile main before retrying. No branches were changed.'
        }

        Invoke-Git switch main
        Invoke-Git merge --ff-only upstream/main
        if (@(Invoke-Git branch --list personal).Count -eq 0) {
            Invoke-Git switch -c personal
        } else {
            Invoke-Git switch personal
        }

        try {
            Invoke-Git merge --no-edit main
        } catch {
            throw "$($_.Exception.Message)`nIf there are conflicts, resolve them, git add the resolved files, then run git merge --continue. To abort the merge, run git merge --abort. Work has been left in place."
        }
    }

    if (@(Invoke-Git diff --name-only --diff-filter=U).Count -ne 0) {
        throw 'Unresolved merge conflicts remain. Resolve them and git add the resolved files before committing.'
    }

    $mergeHeadPath = Invoke-Git rev-parse --path-format=absolute --git-path MERGE_HEAD
    $pendingMerge = Test-Path -LiteralPath $mergeHeadPath
    $includesUpstream = Test-GitAncestor upstream/main HEAD
    if (-not $Sync -and -not $includesUpstream -and $pendingMerge) {
        foreach ($mergeHead in (Get-Content -LiteralPath $mergeHeadPath -Encoding utf8)) {
            if (Test-GitAncestor upstream/main $mergeHead) {
                $includesUpstream = $true
                break
            }
        }
    }
    if (-not $includesUpstream) {
        throw "personal is behind or diverged from upstream/main. Run: $syncCommand"
    }

    $revision = Invoke-Git log -1 '--format=%h %s'
    $status = Invoke-Git status --short --branch
    if ($pendingMerge) {
        Write-Host "Pending merge on personal includes the freshly fetched upstream/main through HEAD or a merge parent. The merge is not committed yet. HEAD: $revision"
    } else {
        Write-Host "personal includes the freshly fetched upstream/main. HEAD: $revision"
    }
    $status
    exit 0
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}
