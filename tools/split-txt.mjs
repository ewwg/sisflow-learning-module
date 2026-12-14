/**
 * split-txt.mjs — берёт txt-файл с несколькими JSON и разбивает на отдельные файлы.
 *
 * Вход:  один .txt файл, где подряд идут JSON-объекты
 * Выход: папка с файлами <file_name>.json
 *
 * Использование:
 *   node tools/split-txt.mjs <input.txt> <output-dir>
 */

import { readFileSync, writeFileSync, mkdirSync, existsSync } from "fs";
import { join, basename } from "path";

const [, , inputPath, outputDir] = process.argv;

if (!inputPath || !outputDir) {
  console.error("Usage: node split-txt.mjs <input.txt> <output-dir>");
  process.exit(1);
}

if (!existsSync(outputDir)) mkdirSync(outputDir, { recursive: true });

const raw = readFileSync(inputPath, "utf-8");
console.log(`Файл: ${basename(inputPath)} (${raw.length} chars)`);

// ищем все позиции "file_name": в тексте — это маркеры начала каждого блока
const marker = '"file_name":';
const positions = [];
let i = 0;
while ((i = raw.indexOf(marker, i)) !== -1) {
  positions.push(i);
  i++;
}

console.log(`Найдено блоков: ${positions.length}\n`);

let saved = 0;
let failed = 0;

for (let n = 0; n < positions.length; n++) {
  const start = positions[n];
  const end = n + 1 < positions.length ? positions[n + 1] : raw.length;

  // ищем открывающую { перед marker — это начало JSON
  const openBrace = raw.lastIndexOf("{", start);
  if (openBrace === -1) {
    console.log(`  [${n}] не найден открывающий {`);
    failed++;
    continue;
  }

  // закрывающая } — до следующего { или до конца
  const nextOpen = n + 1 < positions.length
    ? raw.lastIndexOf("{", end)
    : -1;
  const closeBrace = nextOpen !== -1
    ? raw.lastIndexOf("}", nextOpen)
    : raw.lastIndexOf("}");

  if (closeBrace <= openBrace) {
    console.log(`  [${n}] не найден закрывающий }`);
    failed++;
    continue;
  }

  const chunk = raw.slice(openBrace, closeBrace + 1);

  // парсим, чтобы получить file_name
  let parsed;
  try {
    parsed = JSON.parse(chunk);
  } catch (e) {
    // пробуем почистить вручную — часто бывает двойная запятая или лишний \r
    const cleaned = chunk
      .replace(/,\s*,/g, ",")
      .replace(/,\s*([}\]])/g, "$1")
      .replace(/[\u201C\u201D]/g, '"');

    try {
      parsed = JSON.parse(cleaned);
    } catch (e2) {
      console.log(`  [${n}] JSON сломан: ${e2.message.slice(0, 80)}`);
      failed++;
      continue;
    }
  }

  const name = (parsed.file_name || `block_${String(n).padStart(3, "0")}.jpg`)
    .replace(/\.jpg$/i, ".json");

  const outPath = join(outputDir, name);
  writeFileSync(outPath, JSON.stringify(parsed, null, 2), "utf-8");
  console.log(`  [${n}] → ${name}  (${chunk.length} chars)`);
  saved++;
}

console.log(`\nСохранено: ${saved}`);
console.log(`Провалено: ${failed}`);
console.log(`Папка:     ${outputDir}`);