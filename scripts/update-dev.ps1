[CmdletBinding()]
param(
    [string]$Go = 'go'
)

$ErrorActionPreference = 'Stop'
$goCommand = (Get-Command $Go -CommandType Application).Source
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root 'dist'
New-Item -ItemType Directory -Path $dist -Force | Out-Null

$target = Join-Path $dist 'Island-dev.exe'
$legacy = Join-Path $dist 'Island-dev-next.exe'
$stage = Join-Path $dist ('Island-dev-' + [guid]::NewGuid() + '.exe')
$backup = "$stage.bak"
$replaced = $false
$previousCgo = $env:CGO_ENABLED

Push-Location $root
try {
    $env:CGO_ENABLED = '0'
    & $goCommand build -mod=readonly -tags mygo_nowebview -ldflags '-H windowsgui -X main.buildMode=development' -o $stage .
    if ($LASTEXITCODE -ne 0) {
        throw "开发版构建失败，退出码 $LASTEXITCODE"
    }

    $running = Get-Process -Name 'Island-dev', 'Island-dev-next' -ErrorAction SilentlyContinue |
        Where-Object { $_.Path -in @($target, $legacy) }
    foreach ($app in $running) {
        if ($app.HasExited) { continue }
        if (-not $app.CloseMainWindow() -or -not $app.WaitForExit(5000)) {
            if (-not $app.HasExited) {
                throw "开发版未能退出。请通过开发版托盘菜单退出后重试。PID $($app.Id)"
            }
        }
    }

    if (Test-Path -LiteralPath $target) {
        [IO.File]::Replace($stage, $target, $backup)
    } else {
        [IO.File]::Move($stage, $target)
    }
    $replaced = $true

    $app = Start-Process -FilePath $target -WorkingDirectory $dist -PassThru
    for ($i = 0; $i -lt 40; $i++) {
        $app.Refresh()
        if ($app.HasExited) { throw "开发版启动后退出，退出码 $($app.ExitCode)" }
        if ($app.MainWindowHandle -ne 0) { break }
        Start-Sleep -Milliseconds 150
    }
    $app.Refresh()
    if ($app.MainWindowHandle -eq 0) {
        throw "开发版进程已启动，但未检测到窗口。PID $($app.Id)"
    }
    [pscustomobject]@{ PID = $app.Id; Path = $app.Path; Window = $app.MainWindowTitle }
} catch {
    if ($replaced -and (Test-Path -LiteralPath $backup) -and ($null -eq $app -or $app.HasExited)) {
        [IO.File]::Replace($backup, $target, $stage)
    }
    throw
} finally {
    Pop-Location
    $env:CGO_ENABLED = $previousCgo
    foreach ($temporary in @($stage, $backup)) {
        if (Test-Path -LiteralPath $temporary) {
            Remove-Item -LiteralPath $temporary
        }
    }
}
