<#
.SYNOPSIS
    Hits every endpoint of a running Relay instance and reports the results.
    Run scripts\run.ps1 in one terminal, this in another.

.NOTES
    Works on both Windows PowerShell 5.1 (built into Windows) and PowerShell 7+.
    No modules required.

.EXAMPLE
    PS> .\scripts\smoke.ps1
    PS> .\scripts\smoke.ps1 -BaseUrl http://localhost:9090
#>
[CmdletBinding()]
param(
    [string]$BaseUrl = 'http://127.0.0.1:8080'
)

$ErrorActionPreference = 'Continue'
$script:pass = 0
$script:fail = 0

# Read a response body from an exception's response stream.
# Both PS 5.1 (HttpWebResponse) and PS 7 (HttpResponseMessage) expose
# .Response, but the body must be read differently.
function Get-ErrorBody {
    param($Exception)
    try {
        $resp = $Exception.Response
        if ($null -eq $resp) { return '' }

        if ($resp -is [System.Net.HttpWebResponse]) {
            $stream = $resp.GetResponseStream()
            $stream.Position = 0
            $reader = New-Object System.IO.StreamReader($stream)
            return $reader.ReadToEnd()
        }
        # PowerShell 7 HttpResponseMessage
        if ($resp.Content) {
            return $resp.Content.ReadAsStringAsync().GetAwaiter().GetResult()
        }
    } catch { }
    return ''
}

function Get-ErrorStatus {
    param($Exception)
    try {
        if ($null -ne $Exception.Response) { return [int]$Exception.Response.StatusCode }
    } catch { }
    return 0
}

function Test-Endpoint {
    param(
        [Parameter(Mandatory)][string]$Name,
        [Parameter(Mandatory)][string]$Method,
        [Parameter(Mandatory)][string]$Path,
        [Parameter(Mandatory)][int]$ExpectStatus,
        [string]$ExpectBodyContains
    )

    $uri = "$BaseUrl$Path"
    $status = 0
    $body = ''

    try {
        $resp = Invoke-WebRequest -Uri $uri -Method $Method -UseBasicParsing -TimeoutSec 5
        $status = [int]$resp.StatusCode
        $body = $resp.Content
    } catch {
        $status = Get-ErrorStatus $_.Exception
        $body = Get-ErrorBody $_.Exception
        if ($status -eq 0) {
            $body = $_.Exception.Message
        }
    }

    $ok = ($status -eq $ExpectStatus)
    if ($ok -and $ExpectBodyContains) {
        $ok = ($body -replace '\s', '') -like "*$($ExpectBodyContains -replace '\s', '')*"
    }

    if ($ok) {
        Write-Host ("  PASS  {0,-16} {1,-5} {2,-16} -> {3}" -f $Name, $Method, $Path, $status) -ForegroundColor Green
        $script:pass++
    } else {
        Write-Host ("  FAIL  {0,-16} {1,-5} {2,-16} -> {3} (want {4})" -f $Name, $Method, $Path, $status, $ExpectStatus) -ForegroundColor Red
        Write-Host "        body: $body" -ForegroundColor DarkRed
        $script:fail++
    }
}

Write-Host ''
Write-Host "Smoke-testing $BaseUrl" -ForegroundColor Cyan
Write-Host ''

Test-Endpoint -Name 'liveness'      -Method GET  -Path '/healthz'      -ExpectStatus 200 -ExpectBodyContains '"status":"ok"'
Test-Endpoint -Name 'readiness'     -Method GET  -Path '/readyz'       -ExpectStatus 200 -ExpectBodyContains '"status":"ready"'
Test-Endpoint -Name 'service info'  -Method GET  -Path '/api/v1/info'  -ExpectStatus 200 -ExpectBodyContains '"service":"relay"'
Test-Endpoint -Name 'unknown route' -Method GET  -Path '/api/v1/nope'  -ExpectStatus 404
Test-Endpoint -Name 'wrong method'  -Method POST -Path '/healthz'      -ExpectStatus 405

Write-Host ''
if ($script:fail -eq 0) {
    Write-Host "Result: $script:pass passed, 0 failed" -ForegroundColor Green
} else {
    Write-Host "Result: $script:pass passed, $script:fail failed" -ForegroundColor Red
}
Write-Host ''

if ($script:fail -gt 0) { exit 1 }
exit 0
