/**
 * extract-jsons.mjs — извлекает все объекты из файла с несколькими JSON-блоками.
 *
 * Использование:
 *   node tools/extract-jsons.mjs <input-file> <output-dir>
 *
 * Пример:
 *   node tools/extract-jsons.mjs "C:/in/all.json" "C:/out/chunks"
 *
 * Что делает:
 *   1. Пытается JSON.parse весь файл — если валидный, берёт верхний массив.
 *   2. Если не вышло — сканирует файл как текст, находит ВСЕ top-level {...}
 *      (учитывает вложенность, строки, escape-последовательности).
 *   3. Дедуплицирует по SHA1 содержимого.
 *   4. Сохраняет каждый в отдельный файл NNNN.json.
 */

import { readFileSync, writeFileSync, mkdirSync, existsSync } from "fs";
import { join, basename } from "path";
import { createHash } from "crypto";

const [, , inputFile, outputDir] = process.argv;
if (!inputFile || !outputDir) {
  console.error("Usage: node tools/extract-jsons.mjs <input-file> <output-dir>");
  process.exit(1);
}

if (!existsSync(outputDir)) mkdirSync(outputDir, { recursive: true });

const raw = readFileSync(inputFile, "utf-8");
console.log(`Входной:  ${inputFile}`);
console.log(`Размер:   ${(raw.length / 1024).toFixed(1)} KB`);
console.log(`Выход:    ${outputDir}`);
console.log(``);


// ============================================================
// TOKENIZER — найти все top-level {...} с учётом вложенности
// ============================================================

function extractTopLevelObjects(text) {
  const objects = [];
  let skipped = 0;
  let i = 0;
  const n = text.length;

  while (i < n) {
    // ищем начало {
    while (i < n && text[i] !== "{") i++;
    if (i >= n) break;

    const start = i;
    let depth = 0;
    let inString = false;
    let escape = false;

    while (i < n) {
      const c = text[i];

      if (escape) { escape = false; i++; continue; }
      if (c === "\\") { escape = true; i++; continue; }
      if (c === '"') { inString = !inString; i++; continue; }
      if (inString) { i++; continue; }

      if (c === "{") depth++;
      else if (c === "}") {
        depth--;
        if (depth === 0) {
          const chunk = text.slice(start, i + 1);
          try {
            objects.push(JSON.parse(chunk));
          } catch {
            skipped++;
          }
          i++;
          break;
        }
      }
      i++;
    }
  }

  return { objects, skipped };
}


// ============================================================
// СТРАТЕГИЯ 1: обычный JSON.parse
// ============================================================

let allObjects = [];

try {
  const parsed = JSON.parse(raw);

  if (Array.isArray(parsed)) {
    allObjects = parsed.filter(x => x && typeof x === "object" && !Array.isArray(x));
    console.log(`Стратегия: JSON.parse → массив (${allObjects.length} объектов)`);
  } else if (parsed && typeof parsed === "object") {
    const nestedArrays = Object.values(parsed).filter(
      v => Array.isArray(v) && v.length && typeof v[0] === "object"
    );
    if (nestedArrays.length === 1 && Object.keys(parsed).length === 1) {
      allObjects = nestedArrays[0].filter(x => x && typeof x === "object");
      console.log(`Стратегия: JSON.parse → вложенный массив (${allObjects.length} объектов)`);
    } else {
      allObjects = [parsed];
      console.log(`Стратегия: JSON.parse → одиночный объект`);
    }
  }
} catch (e) {
  console.log(`JSON.parse не справился: ${e.message.slice(0, 80)}`);
  console.log(`Стратегия: tokenizer (поиск всех top-level {...})`);
  const r = extractTopLevelObjects(raw);
  allObjects = r.objects;
  console.log(`  найдено: ${r.objects.length}  битых чанков: ${r.skipped}`);
}


// ============================================================
// DEDUP по SHA1
// ============================================================

const seen = new Set();
const unique = [];

for (const obj of allObjects) {
  let hash;
  try {
    hash = createHash("sha1").update(JSON.stringify(obj)).digest("hex");
  } catch {
    continue;
  }
  if (seen.has(hash)) continue;
  seen.add(hash);
  unique.push(obj);
}

console.log(``);
console.log(`Всего объектов:     ${allObjects.length}`);
console.log(`Уникальных:         ${unique.length}`);
console.log(`Дублей:             ${allObjects.length - unique.length}`);


// ============================================================
// СОХРАНЕНИЕ
// ============================================================



// ============================================================
// СОХРАНЕНИЕ — имя файла из file_name
// ============================================================

// Нормализация имени: "332.jpg" → "332", "001.JPG" → "001"
function extractName(obj) {
  const fn = obj?.file_name;
  if (typeof fn !== "string" || !fn.trim()) return null;
  // убираем расширение
  let name = fn.replace(/\.[a-zA-Z0-9]+$/, "");
  // убираем опасные символы
  name = name.replace(/[^\w\-]/g, "_");
  // убираем ведущие/замыкающие подчёркивания
  name = name.replace(/^_+|_+$/g, "");
  return name || null;
}

// Дедуп по имени
const usedNames = new Set();
const baseName = basename(inputFile)
  .replace(/\.json$/i, "")
  .replace(/[^\w\-]+/g, "_")
  .slice(0, 40);

let saved = 0;
let byFieldName = 0;
let byFallback = 0;

for (let i = 0; i < unique.length; i++) {
  const obj = unique[i];
  const fromField = extractName(obj);

  let name;
  if (fromField) {
    name = fromField;
    byFieldName++;
  } else {
    name = `${baseName}-${String(i + 1).padStart(4, "0")}`;
    byFallback++;
  }

  // если имя уже занято — добавляем суффикс -2, -3, ...
  let candidate = name;
  let suffix = 2;
  while (usedNames.has(candidate)) {
    candidate = `${name}-${suffix}`;
    suffix++;
  }
  usedNames.add(candidate);

  const outFile = join(outputDir, `${candidate}.json`);
  writeFileSync(outFile, JSON.stringify(obj, null, 2), "utf-8");
  saved++;
}

console.log(``);
console.log(`✓ Сохранено ${saved} файлов`);
console.log(`  из file_name:     ${byFieldName}`);
console.log(`  fallback:         ${byFallback}`);

