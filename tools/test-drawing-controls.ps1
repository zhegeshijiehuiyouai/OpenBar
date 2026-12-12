param([string]$OutputDirectory = '')

$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [Console]::OutputEncoding
$repo = Split-Path -Parent $PSScriptRoot
if (!$OutputDirectory) { $OutputDirectory = Join-Path $repo 'outputs/drawing-controls-tests' }
$shots = [System.IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Force -Path $shots | Out-Null
$previousShots = $env:CANDLE_SHOTS
Push-Location (Join-Path $repo 'work')
try {
    $env:CANDLE_SHOTS = $shots
    go test -count=1 -run 'TestDrawing|TestPathEndpoint|TestSettingsColor|TestSaveAsDefault|TestChartPointerRetainedBudget|TestEnglishShowsNoChinese|TestPortable' .
    if ($LASTEXITCODE -ne 0) { throw 'Drawing controls or settings color regression tests failed.' }
    go test -count=1 ./lang ./internal/appdata
    if ($LASTEXITCODE -ne 0) { throw 'Translation or portable data regression tests failed.' }
    Write-Output ('Drawing controls tests passed. Screenshots: ' + $shots)
}
finally {
    $env:CANDLE_SHOTS = $previousShots
    Pop-Location
}
