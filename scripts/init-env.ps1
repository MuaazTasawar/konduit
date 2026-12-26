# Creates .env in the project root with random secrets. Never overwrites one.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$target = Join-Path $root '.env'
if (Test-Path $target) { Write-Host ".env already exists, nothing changed."; exit 0 }

function New-Secret {
    $bytes = New-Object byte[] 24
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    $rng.GetBytes($bytes)
    $rng.Dispose()
    -join ($bytes | ForEach-Object { $_.ToString('x2') })
}

$lines = Get-Content (Join-Path $root '.env.example') | ForEach-Object {
    if ($_ -match '^(CLICKHOUSE_PASSWORD|INGEST_API_KEY|READ_API_KEY|DASHBOARD_PASSWORD)=$') { $_ + (New-Secret) } else { $_ }
}
# Written without a byte order mark, which docker compose would read as part of the first line.
[System.IO.File]::WriteAllLines($target, [string[]]$lines)
Write-Host "Created .env. The dashboard login is DASHBOARD_USER and DASHBOARD_PASSWORD in that file."
