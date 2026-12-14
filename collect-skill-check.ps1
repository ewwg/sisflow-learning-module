
param(
    [string]$Root = (Get-Location).Path,
    [string]$Output = (Join-Path (Get-Location).Path "sisflow-skill-check")
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path (Join-Path $Root ".git")) -and
    -not (Test-Path (Join-Path $Root "go.mod"))) {
    Write-Host "Предупреждение: в Root не найден .git или go.mod."
}

New-Item -ItemType Directory -Force -Path $Output | Out-Null
$SourceDir = Join-Path $Output "source"
New-Item -ItemType Directory -Force -Path $SourceDir | Out-Null

# Конкретные файлы цепочки skill → assessment → mentoring → HTTP.
$TargetNames = @(
    "compiler.go",
    "compiler_test.go",
    "exercise.go",
    "assessment.go",
    "assessment_test.go",
    "mentoring.go",
    "learning_runtime.go",
    "learning_handler.go"
)

$Exclude = '\\(vendor|\.git|node_modules|bin|dist|build)\\'

$AllFiles = Get-ChildItem -Path $Root -Recurse -File |
    Where-Object {
        $_.FullName -notmatch $Exclude
    }

$Selected = @{}

# Сначала собираем файлы с известными именами.
foreach ($File in $AllFiles) {
    if ($TargetNames -contains $File.Name) {
        $Relative = $File.FullName.Substring($Root.Length).TrimStart('\','/')
        $Selected[$Relative] = $File
    }
}

# Затем ищем места, где skill проходит через другие файлы.
$Patterns = @(
    'skill_code',
    'SkillAssessment',
    'OperationAssessment',
    'BuildAssessment',
    'RuntimeExercise',
    'answer_submitted',
    'mentoring_generated',
    'initial_diagnostic_not_recorded',
    'type Evaluation struct',
    'type Exercise struct'
)

$SearchFiles = $AllFiles | Where-Object {
    $_.Extension -in @(".go", ".json", ".yaml", ".yml")
}

$Hits = foreach ($File in $SearchFiles) {
    Select-String -Path $File.FullName -Pattern $Patterns `
        -Context 3,3 -ErrorAction SilentlyContinue
}

$Hits | ForEach-Object {
    $Relative = $_.Path.Substring($Root.Length).TrimStart('\','/')
    "===== $Relative : $($_.LineNumber) ====="
    $_.Context.PreContext
    $_.Line
    $_.Context.PostContext
    ""
} | Set-Content -Path (Join-Path $Output "search-hits.txt") -Encoding UTF8

# Копируем найденные исходники с сохранением структуры каталогов.
foreach ($Entry in $Selected.GetEnumerator()) {
    $Destination = Join-Path $SourceDir $Entry.Key
    $Parent = Split-Path $Destination -Parent
    New-Item -ItemType Directory -Force -Path $Parent | Out-Null
    Copy-Item $Entry.Value.FullName $Destination -Force
}

# Манифест: что попало в архив.
$Selected.Keys | Sort-Object |
    Set-Content (Join-Path $Output "manifest.txt") -Encoding UTF8

$Zip = "$Output.zip"
if (Test-Path $Zip) {
    Remove-Item $Zip -Force
}

Compress-Archive -Path (Join-Path $Output "*") -DestinationPath $Zip -Force

Write-Host ""
Write-Host "Done:"
Write-Host $Zip
Write-Host "Source files: $($Selected.Count)"
Write-Host "Search matches: $(@($Hits).Count)"
