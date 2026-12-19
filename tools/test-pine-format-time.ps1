param([string]$ScriptPath = '')

$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [Console]::OutputEncoding
if ($ScriptPath) { $ScriptPath = (Resolve-Path -LiteralPath $ScriptPath).Path }
$repo = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $repo 'work')
try {
    go test -count=1 ./pine -run 'FormatTime|TestArrayPercentile'
    if ($LASTEXITCODE -ne 0) { throw 'Pine time formatting regressions failed.' }
    go test -count=1 . -run 'TestCustomFormatTimeChart|TestEnglishShowsNoChinese|TestPortable'
    if ($LASTEXITCODE -ne 0) { throw 'Date label, translation or portable data regressions failed.' }
    if ($ScriptPath) {
        foreach ($bars in @(600, 2500)) {
            go run ./cmd/pinecheck -bars $bars $ScriptPath
            if ($LASTEXITCODE -ne 0) { throw "Pine script failed on $bars bars." }
        }
    }
}
finally {
    Pop-Location
}
