<#
.SYNOPSIS
    Starts Relay locally with development settings.

.EXAMPLE
    PS> .\scripts\run.ps1
    PS> .\scripts\run.ps1 -Port 9090 -LogFormat json
    PS> .\scripts\run.ps1 -Build      # compile first, then run the binary
#>
[CmdletBinding()]
param(
    [int]$Port = 8080,
    [string]$Host_ = '127.0.0.1',
    [ValidateSet('debug', 'info', 'warn', 'error')]
    [string]$LogLevel = 'debug',
    [ValidateSet('text', 'json')]
    [string]$LogFormat = 'text',
    [switch]$Build
)

$ErrorActionPreference = 'Stop'

$env:APP_ENV      = 'local'
$env:APP_HOST     = $Host_
$env:APP_PORT     = "$Port"
$env:LOG_LEVEL    = $LogLevel
$env:LOG_FORMAT   = $LogFormat

Write-Host "Relay -> http://${Host_}:${Port}" -ForegroundColor Cyan
Write-Host "  GET  /healthz        liveness probe"   -ForegroundColor DarkGray
Write-Host "  GET  /readyz         readiness probe"  -ForegroundColor DarkGray
Write-Host "  GET  /api/v1/info    build & uptime"   -ForegroundColor DarkGray
Write-Host "Press Ctrl+C to stop (graceful shutdown)." -ForegroundColor DarkGray
Write-Host ''

if ($Build) {
    New-Item -ItemType Directory -Force -Path bin | Out-Null
    go build -trimpath -ldflags "-X main.version=dev" -o bin/relay.exe ./cmd/relay
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & ./bin/relay.exe
} else {
    go run ./cmd/relay
}
