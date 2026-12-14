$ErrorActionPreference = "Stop"

$enc = New-Object System.Text.UTF8Encoding $false


$folders = @(
    ".\frontend\src\appshell",
    ".\frontend\src\learning\styles",
    ".\frontend\src\practice",
    ".\frontend\src\catalog2"
)


$replacements = @(
  
    @{ From = "#fcf8f6"; To = "var(--bg)" },
    @{ From = "#fffaf8"; To = "var(--accent-bg)" },
    @{ From = "#faf5f2"; To = "var(--soft)" },
    @{ From = "#f2e6e1"; To = "var(--line)" },
    @{ From = "#f0e1dc"; To = "var(--line-soft)" },
    @{ From = "#e6d2cb"; To = "var(--line-strong)" },
    @{ From = "#2a211d"; To = "var(--ink)" },
    @{ From = "#8c7870"; To = "var(--sub)" },
    @{ From = "#b08d83"; To = "var(--sub-2)" },
    @{ From = "#bc7c6c"; To = "var(--accent)" },
    @{ From = "#b88273"; To = "var(--accent-dark)" },
    @{ From = "#d4a395"; To = "var(--accent-light)" },
    @{ From = "#d9cbc7"; To = "var(--soft-2)" },
    @{ From = "#594a42"; To = "var(--ink-2)" },


    @{ From = "#ffffff"; To = "var(--card)" },
    @{ From = "#fff";    To = "var(--card)" },

    @{ From = "border-radius: 14px"; To = "border-radius: var(--radius)" },
    @{ From = "border-radius: 10px"; To = "border-radius: var(--radius-sm)" },

    @{ From = '"Playfair Display", Georgia, serif'; To = "var(--font-serif)" }
)

$total = 0
$files = 0

foreach ($folder in $folders) {
    if (-not (Test-Path $folder)) {
        Write-Host "skip: $folder (not found)" -ForegroundColor DarkGray
        continue
    }

    $cssFiles = Get-ChildItem -Path $folder -Filter "*.css" -File

    foreach ($file in $cssFiles) {
        $content = [System.IO.File]::ReadAllText($file.FullName, $enc)
        $original = $content
        $count = 0

        foreach ($r in $replacements) {
            $before = $content
            $content = $content.Replace($r.From, $r.To)
            if ($content -ne $before) {
                $count++
            }
        }

   

        if ($content -ne $original) {
            [System.IO.File]::WriteAllText($file.FullName, $content, $enc)
            Write-Host ("  {0,-40} {1} замен" -f $file.Name, $count) -ForegroundColor Green
            $total += $count
            $files++
        } else {
            Write-Host ("  {0,-40} без изменений" -f $file.Name) -ForegroundColor DarkGray
        }
    }
}

Write-Host ""
Write-Host "Total: $files files, $total changed" -ForegroundColor Cyan