[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [ValidatePattern('^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$')]
    [string]$Version,
    [string]$Go = 'go',
    [string]$Iscc
)

$ErrorActionPreference = 'Stop'
$goCommand = (Get-Command $Go -CommandType Application).Source
if (-not $Iscc) {
    $Iscc = (Get-Command ISCC.exe -CommandType Application -ErrorAction SilentlyContinue).Source
    if (-not $Iscc) {
        $Iscc = Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6\ISCC.exe'
    }
}
$compiler = (Get-Command $Iscc -CommandType Application).Source
$root = Split-Path -Parent $PSScriptRoot
$output = Join-Path $root "dist\release-$Version"
$payload = Join-Path $output 'payload\Island.exe'
$previousCgo, $previousOS, $previousArch = $env:CGO_ENABLED, $env:GOOS, $env:GOARCH
Push-Location $root
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    & $goCommand build -mod=readonly -tags mygo_nowebview -ldflags "-H windowsgui -X main.appVersion=$Version" -o $payload .
    if ($LASTEXITCODE -ne 0) { throw "正式版构建失败，退出码 $LASTEXITCODE" }
    $installerScript = Join-Path $PSScriptRoot 'windows-installer.iss'
    & $compiler /Qp "/DIslandVersion=$($Version.Substring(1))" "/DIslandExecutable=$payload" "/O$output" $installerScript
    if ($LASTEXITCODE -ne 0) { throw "安装包构建失败，退出码 $LASTEXITCODE" }
    Get-FileHash -LiteralPath (Join-Path $output 'Island-Setup.exe') -Algorithm SHA256
} finally {
    Pop-Location
    $env:CGO_ENABLED = $previousCgo
    $env:GOOS = $previousOS
    $env:GOARCH = $previousArch
}
