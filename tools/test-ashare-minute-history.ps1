param([switch]$Live, [string]$Symbol = 'SSE:600795')

$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [Console]::OutputEncoding
$repo = Split-Path -Parent $PSScriptRoot
$previousLive = $env:CANDLE_LIVE
$previousSymbol = $env:CANDLE_TDX_SYMBOL
$previousShots = $env:CANDLE_SHOTS
$shots = Join-Path $repo 'outputs/minute-history/screenshots'
New-Item -ItemType Directory -Force -Path $shots | Out-Null
Push-Location (Join-Path $repo 'work')
try {
    $env:CANDLE_LIVE = ''
    $env:CANDLE_SHOTS = $shots
    go test -count=1 -run 'TestTDX|TestTencentKeepsTheOlderMinutes' ./market
    if ($LASTEXITCODE -ne 0) { throw 'A-share history regressions failed.' }
    go test -count=1 -run 'TestAShareMinuteHistory|TestPortable|TestEnglishShowsNoChinese' .
    if ($LASTEXITCODE -ne 0) { throw 'Chart or portable regressions failed.' }
    if ($Live) {
        $env:CANDLE_LIVE = '1'
        $env:CANDLE_TDX_SYMBOL = $Symbol
        go test -count=1 -v -run '^TestTDXLive$' ./market
        if ($LASTEXITCODE -ne 0) { throw 'Live minute history verification failed.' }
    }
}
finally {
    $env:CANDLE_LIVE = $previousLive
    $env:CANDLE_TDX_SYMBOL = $previousSymbol
    $env:CANDLE_SHOTS = $previousShots
    Pop-Location
}
