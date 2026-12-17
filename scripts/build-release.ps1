[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [ValidatePattern('^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$')]
    [string]$Version,
    [string]$Go = 'go'
)

$ErrorActionPreference = 'Stop'
$goCommand = (Get-Command $Go -CommandType Application).Source
$root = Split-Path -Parent $PSScriptRoot
$output = Join-Path $root ("dist\release-$Version\Island.exe")
$previousCgo, $previousOS, $previousArch = $env:CGO_ENABLED, $env:GOOS, $env:GOARCH
Push-Location $root
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    & $goCommand build -mod=readonly -tags mygo_nowebview -ldflags "-H windowsgui -X main.appVersion=$Version" -o $output .
    if ($LASTEXITCODE -ne 0) { throw "正式版构建失败，退出码 $LASTEXITCODE" }
    Get-FileHash -LiteralPath $output -Algorithm SHA256
} finally {
    Pop-Location
    $env:CGO_ENABLED = $previousCgo
    $env:GOOS = $previousOS
    $env:GOARCH = $previousArch
}
