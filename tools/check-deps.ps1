$ErrorActionPreference = "Stop"

$root = Join-Path (Get-Location) "src"

if (-not (Test-Path $root)) {
    Write-Error "Не найден каталог: $root"
    exit 1
}

$files = Get-ChildItem `
    -Path $root `
    -Recurse `
    -File `
    -Include *.js,*.jsx,*.ts,*.tsx

Write-Host ""
Write-Host "=== SISFLOW FRONTEND DEPENDENCY CHECK ===" -ForegroundColor Cyan
Write-Host "ROOT: $root"
Write-Host ""

# ------------------------------------------------------------
# 1. Собираем все файлы
# ------------------------------------------------------------

$fileMap = @{}

foreach ($file in $files) {
    $relative = $file.FullName.Substring($root.Length + 1)
    $relative = $relative -replace "\\", "/"

    $fileMap[$relative] = $file.FullName
}

# ------------------------------------------------------------
# 2. Собираем import / export ... from / require
# ------------------------------------------------------------

$references = @()

$patterns = @(
    'from\s+["'']([^"'']+)["'']',
    'import\s*\(\s*["'']([^"'']+)["'']\s*\)',
    'import\s+["'']([^"'']+)["'']',
    'require\s*\(\s*["'']([^"'']+)["'']\s*\)'
)

foreach ($file in $files) {

    $content = Get-Content `
        -LiteralPath $file.FullName `
        -Raw

    foreach ($pattern in $patterns) {

        $matches = [regex]::Matches(
            $content,
            $pattern
        )

        foreach ($match in $matches) {

            $specifier = $match.Groups[1].Value

            $references += [PSCustomObject]@{
                File      = $file.FullName
                Specifier = $specifier
            }
        }
    }
}

# ------------------------------------------------------------
# 3. Resolver относительных импортов
# ------------------------------------------------------------

function Resolve-Import {
    param(
        [string]$Importer,
        [string]$Specifier
    )

    if (-not $Specifier.StartsWith(".")) {
        return $null
    }

    $base = Split-Path `
        -Parent `
        $Importer

    $candidate = [System.IO.Path]::GetFullPath(
        (Join-Path $base $Specifier)
    )

    $extensions = @(
        "",
        ".js",
        ".jsx",
        ".ts",
        ".tsx",
        ".json"
    )

    foreach ($extension in $extensions) {

        $path = $candidate + $extension

        if (Test-Path -LiteralPath $path -PathType Leaf) {
            return [System.IO.Path]::GetFullPath($path)
        }
    }

    # directory/index.*
    if (Test-Path -LiteralPath $candidate -PathType Container) {

        foreach ($extension in @(
            ".js",
            ".jsx",
            ".ts",
            ".tsx"
        )) {

            $index = Join-Path `
                $candidate `
                ("index" + $extension)

            if (Test-Path -LiteralPath $index -PathType Leaf) {
                return [System.IO.Path]::GetFullPath($index)
            }
        }
    }

    return $null
}

# ------------------------------------------------------------
# 4. Проверяем ссылки
# ------------------------------------------------------------

$resolvedReferences = @()

foreach ($reference in $references) {

    $target = Resolve-Import `
        -Importer $reference.File `
        -Specifier $reference.Specifier

    $resolvedReferences += [PSCustomObject]@{
        File      = $reference.File
        Specifier = $reference.Specifier
        Target    = $target
    }
}

# ------------------------------------------------------------
# 5. Broken imports
# ------------------------------------------------------------

Write-Host ""
Write-Host "=== BROKEN IMPORTS ===" -ForegroundColor Yellow

$broken = $resolvedReferences |
    Where-Object {
        $_.Specifier.StartsWith(".") -and
        -not $_.Target
    }

if ($broken.Count -eq 0) {

    Write-Host "NONE" -ForegroundColor Green

} else {

    foreach ($item in $broken) {

        Write-Host ""
        Write-Host "FILE:" -ForegroundColor Red
        Write-Host $item.File

        Write-Host "IMPORT:" -ForegroundColor Red
        Write-Host $item.Specifier
    }
}

# ------------------------------------------------------------
# 6. Кто импортирует каждый файл
# ------------------------------------------------------------

$importedFiles = @{}

foreach ($item in $resolvedReferences) {

    if (-not $item.Target) {
        continue
    }

    $target = [System.IO.Path]::GetFullPath(
        $item.Target
    )

    if (-not $importedFiles.ContainsKey($target)) {
        $importedFiles[$target] = @()
    }

    $importedFiles[$target] += $item.File
}

# ------------------------------------------------------------
# 7. Потенциально неиспользуемые файлы
# ------------------------------------------------------------

Write-Host ""
Write-Host "=== FILES WITH NO LOCAL IMPORTERS ===" -ForegroundColor Yellow

$entryCandidates = @(
    "main.jsx",
    "App.jsx"
)

foreach ($file in $files) {

    $full = [System.IO.Path]::GetFullPath(
        $file.FullName
    )

    $relative = $file.FullName.Substring(
        $root.Length + 1
    ) -replace "\\", "/"

    if ($entryCandidates -contains $relative) {
        continue
    }

    if (-not $importedFiles.ContainsKey($full)) {

        Write-Host $relative -ForegroundColor DarkYellow
    }
}

# ------------------------------------------------------------
# 8. Отдельно проверяем интересующие нас legacy-файлы
# ------------------------------------------------------------

$targets = @(
    "runtime/telemetry.js",
    "runtime/LessonFlow.jsx",
    "runtime/LessonPlayer.jsx",
    "runtime/ExerciseRenderer.jsx",
    "runtime/exercise/ExerciseContext.jsx",
    "runtime/exercise/ExerciseRuntime.js",
    "runtime/exercise/ExerciseSession.js",
    "runtime/reaction/ActionReaction.jsx",
    "runtime/reaction/HintReaction.jsx",
    "runtime/reaction/MessageReaction.jsx",
    "runtime/reaction/ReactionRenderer.jsx",
    "runtime/renderers/SingleChoice.jsx",
    "runtime/renderers/TextInput.jsx",
    "screens/Exercise.jsx",
    "screens/Result.jsx",
    "screens/Lesson.jsx",
    "screens/Learn.jsx",
    "learning/LearningScreen.jsx",
    "learning/ElementRenderer.jsx",
    "repositories/LessonRepository.js"
)

Write-Host ""
Write-Host "=== TARGET FILE USAGE ===" -ForegroundColor Cyan

foreach ($relative in $targets) {

    $full = Join-Path $root ($relative -replace "/", "\")

    if (-not (Test-Path -LiteralPath $full)) {
        Write-Host ""
        Write-Host "$relative : MISSING" -ForegroundColor Red
        continue
    }

    $full = [System.IO.Path]::GetFullPath($full)

    Write-Host ""
    Write-Host $relative -ForegroundColor White

    if ($importedFiles.ContainsKey($full)) {

        Write-Host "  IMPORTED BY:" -ForegroundColor Green

        foreach ($importer in $importedFiles[$full] | Sort-Object -Unique) {

            $display = $importer.Substring(
                $root.Length + 1
            ) -replace "\\", "/"

            Write-Host "    $display"
        }

    } else {

        Write-Host "  IMPORTED BY: NONE" -ForegroundColor DarkYellow
    }
}

# ------------------------------------------------------------
# 9. Специально проверяем telemetry.js
# ------------------------------------------------------------

Write-Host ""
Write-Host "=== TELEMETRY ===" -ForegroundColor Cyan

$telemetry = Join-Path $root "runtime\telemetry.js"

if (Test-Path -LiteralPath $telemetry) {

    $telemetryFull = [System.IO.Path]::GetFullPath(
        $telemetry
    )

    if ($importedFiles.ContainsKey($telemetryFull)) {

        Write-Host "runtime/telemetry.js IS USED" -ForegroundColor Green

        foreach (
            $importer in
            $importedFiles[$telemetryFull] |
            Sort-Object -Unique
        ) {

            $display = $importer.Substring(
                $root.Length + 1
            ) -replace "\\", "/"

            Write-Host "  <- $display"
        }

    } else {

        Write-Host "runtime/telemetry.js HAS NO LOCAL IMPORTERS" `
            -ForegroundColor Yellow
    }

} else {

    Write-Host "runtime/telemetry.js NOT FOUND" `
        -ForegroundColor Red
}

# ------------------------------------------------------------
# 10. App.jsx imports / routes
# ------------------------------------------------------------

Write-Host ""
Write-Host "=== APP ROUTES / SCREEN IMPORTS ===" -ForegroundColor Cyan

$app = Join-Path $root "App.jsx"

if (Test-Path -LiteralPath $app) {

    $appContent = Get-Content `
        -LiteralPath $app `
        -Raw

    $routeMatches = [regex]::Matches(
        $appContent,
        'path\s*=\s*["'']([^"'']+)["'']'
    )

    foreach ($match in $routeMatches) {
        Write-Host "ROUTE: $($match.Groups[1].Value)"
    }

    Write-Host ""
    Write-Host "SCREEN IMPORTS:"

    $appImports = [regex]::Matches(
        $appContent,
        'import\s+([A-Za-z0-9_]+)\s+from\s+["'']([^"'']+)["'']'
    )

    foreach ($match in $appImports) {

        Write-Host (
            "  {0} <- {1}" -f
            $match.Groups[1].Value,
            $match.Groups[2].Value
        )
    }
}

# ------------------------------------------------------------
# END
# ------------------------------------------------------------

Write-Host ""
Write-Host "=== CHECK COMPLETE ===" -ForegroundColor Cyan
Write-Host ""