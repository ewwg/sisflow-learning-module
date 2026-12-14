$ErrorActionPreference = 'Stop'

$path = Join-Path (Get-Location) 'cmd/server/main.go'
if (-not (Test-Path -LiteralPath $path)) {
    throw "Run this script from the SisFlow repository root; file not found: $path"
}

$old = 'if len(cfg.LLM.Catalog.Providers) > 0 || len(cfg.LLM.Catalog.Models) > 0 || len(cfg.LLM.Catalog.RoleAssignments) > 0 {'
$new = 'if len(cfg.LLM.Catalog.Providers) > 0 || len(cfg.LLM.Catalog.Models) > 0 || len(cfg.LLM.Catalog.RoleAssignments) > 0 || strings.TrimSpace(cfg.LLM.Catalog.EmbeddingModelID) != "" {'
$content = [System.IO.File]::ReadAllText($path)
$count = ([regex]::Matches($content, [regex]::Escape($old))).Count
if ($count -ne 1) {
    throw "Expected exactly one catalog sync condition in cmd/server/main.go; found $count. No file was changed."
}
$content = $content.Replace($old, $new)
[System.IO.File]::WriteAllText($path, $content, [System.Text.UTF8Encoding]::new($false))
Write-Host 'Updated cmd/server/main.go.'
