# Путь к исходной папке, где лежат вложенные папки
$SourcePath = "C:\Go\sisflow-learning-module-v2\tmp\out"

# Путь к целевой папке, куда будут собраны все файлы
$DestinationPath = "C:\Go\sisflow-learning-module-v2\tmp\all_files"

# Создаем целевую папку, если её нет
if (-not (Test-Path -Path $DestinationPath)) {
    New-Item -ItemType Directory -Path $DestinationPath | Out-Null
}

# Находим все файлы во вложенных папках и переносим их
Get-ChildItem -Path $SourcePath -Recurse -File | ForEach-Object {
    Move-Item -LiteralPath $_.FullName -Destination $DestinationPath
}
