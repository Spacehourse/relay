<#
.SYNOPSIS
    Runs every quality gate CI runs, in order. Use this before `git push`.

.DESCRIPTION
    Windows-native equivalent of `make verify`. No make, no bash, no WSL needed.

.EXAMPLE
    PS> .\scripts\verify.ps1
    PS> .\scripts\verify.ps1 -Race      # also run the race detector (needs gcc)
#>
[CmdletBinding()]
param(
    [switch]$Race,
    [switch]$SkipLint
)

$ErrorActionPreference = 'Stop'
$failed = @()

function Write-Step {
    param([string]$Name)
    Write-Host ""
    Write-Host "==> $Name" -ForegroundColor Cyan
}

function Invoke-Step {
    param(
        [string]$Name,
        [scriptblock]$Block,
        [switch]$Optional
    )
    Write-Step $Name
    & $Block
    if ($LASTEXITCODE -ne 0) {
        if ($Optional) {
            Write-Host "    (skipped — not fatal)" -ForegroundColor DarkYellow
        } else {
            Write-Host "    FAILED (exit $LASTEXITCODE)" -ForegroundColor Red
            $script:failed += $Name
        }
    }
}

# --- 0. Sanity: are we in the module root? -------------------------------
if (-not (Test-Path 'go.mod')) {
    Write-Host "Run this from the repository root (the folder containing go.mod)." -ForegroundColor Red
    exit 1
}

$go = Get-Command go -ErrorAction SilentlyContinue
if (-not $go) {
    Write-Host "Go is not on PATH. Install it: winget install GoLang.Go" -ForegroundColor Red
    exit 1
}
Write-Host "Using $(go version)" -ForegroundColor DarkGray

# --- 1. gofmt ------------------------------------------------------------
Invoke-Step 'gofmt (formatting)' {
    $unformatted = gofmt -l .
    if ($unformatted) {
        Write-Host "These files are not gofmt-clean:" -ForegroundColor Red
        $unformatted | ForEach-Object { Write-Host "  $_" }
        Write-Host "Fix with: gofmt -s -w ." -ForegroundColor Yellow
        exit 1
    }
}

# --- 2. go vet -----------------------------------------------------------
Invoke-Step 'go vet' { go vet ./... }

# --- 3. golangci-lint ----------------------------------------------------
if ($SkipLint) {
    Write-Step 'golangci-lint (skipped)'
} else {
    $lint = Get-Command golangci-lint -ErrorAction SilentlyContinue
    if ($lint) {
        Invoke-Step 'golangci-lint' { golangci-lint run ./... }
    } else {
        Write-Step 'golangci-lint (not installed)'
        Write-Host '  Install: winget install GolangCI.golangci-lint' -ForegroundColor Yellow
    }
}

# --- 4. go mod tidy check ------------------------------------------------
Invoke-Step 'go.mod is tidy' {
    $before = (Get-Content go.mod -Raw)
    go mod tidy
    $after = (Get-Content go.mod -Raw)
    if ($before -ne $after) {
        Write-Host 'go.mod changed after `go mod tidy` — commit the result.' -ForegroundColor Red
        exit 1
    }
}

# --- 5. Tests ------------------------------------------------------------
Invoke-Step 'go test (with coverage)' {
    go test ./... -count=1 -covermode=set -coverprofile=coverage.out
}

if ($Race) {
    Invoke-Step 'go test -race' { go test ./... -count=1 -race } -Optional
}

# --- 6. Build ------------------------------------------------------------
Invoke-Step 'go build' {
    New-Item -ItemType Directory -Force -Path bin | Out-Null
    $env:CGO_ENABLED = '0'
    go build -trimpath -ldflags "-s -w -X main.version=dev" -o bin/relay.exe ./cmd/relay
}

# --- Summary -------------------------------------------------------------
Write-Host ''
if ($failed.Count -eq 0) {
    Write-Host 'ALL CHECKS PASSED — safe to push.' -ForegroundColor Green
    exit 0
}

Write-Host "FAILED CHECKS ($($failed.Count)):" -ForegroundColor Red
$failed | ForEach-Object { Write-Host "  - $_" -ForegroundColor Red }
exit 1
