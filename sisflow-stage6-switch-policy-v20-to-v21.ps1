$ErrorActionPreference = 'Stop'

$configPath = if (-not [string]::IsNullOrWhiteSpace($env:CONFIG_PATH)) {
    $env:CONFIG_PATH
} else {
    '.\config.json'
}

if (-not (Test-Path -LiteralPath $configPath -PathType Leaf)) {
    throw "Config file not found: $configPath. Set CONFIG_PATH or provide .\config.json."
}

$fullPath = (Resolve-Path -LiteralPath $configPath).Path
$raw = Get-Content -LiteralPath $fullPath -Raw -Encoding UTF8
$config = $raw | ConvertFrom-Json

if ($null -eq $config.governance -or $null -eq $config.governance.policy) {
    throw 'Config does not contain governance.policy.'
}

$graphId = [string]$config.governance.policy.graph_id
$version = [int]$config.governance.policy.version
if ($graphId -ne 'sisflow-ai-governance-policy') {
    throw "Unexpected policy graph_id '$graphId'; refusing to modify config."
}
if ($version -eq 21) {
    Write-Host 'Policy graph is already configured at v21; no change made.'
    exit 0
}
if ($version -ne 20) {
    throw "Expected current policy version 20, found $version; refusing to modify config."
}

$backupPath = "$fullPath.before-policy-v21.bak"
if (Test-Path -LiteralPath $backupPath) {
    $stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
    $backupPath = "$fullPath.before-policy-v21-$stamp.bak"
}
Copy-Item -LiteralPath $fullPath -Destination $backupPath
$config.governance.policy.version = 21
$json = $config | ConvertTo-Json -Depth 100
[System.IO.File]::WriteAllText($fullPath, $json + [Environment]::NewLine, [System.Text.UTF8Encoding]::new($false))

Write-Host "Updated only governance.policy.version: 20 -> 21"
Write-Host "Config: $fullPath"
Write-Host "Backup: $backupPath"
Write-Host 'Organization and workflow selections were not changed.'
