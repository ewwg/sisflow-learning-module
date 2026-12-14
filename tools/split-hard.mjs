/**
 * split-hard.mjs — режет коллекции на отдельные photo-файлы.
 *
 * Правильный алгоритм:
 *   - идём по тексту посимвольно
 *   - следим за глубиной скобок и состоянием "внутри строки"
 *   - объект верхнего уровня (depth=0 внутри массива photos) = одно фото
 *
 * Использование:
 *   node tools/split-hard.mjs
 */

import { readFileSync, writeFileSync, readdirSync, existsSync, mkdirSync } from "fs";
import { join } from "path";
import { jsonrepair } from "jsonrepair";

const DIR = "C:/Go/sisflow-learning-module-v2/EXTRACTED/clothing-described/train-00000-of-00004/JSONS";
const OUT = "C:/Go/sisflow-learning-module-v2/EXTRACTED/clothing-described/train-00000-of-00004/CLEAN-V2";

if (!existsSync(OUT)) mkdirSync(OUT, { recursive: true });


// ============================================================
// SANITIZE
// ============================================================

function sanitize(s) {
  s = s.replace(/^\uFEFF/, "");
  s = s.replace(/\u00a0/g, " ");
  s = s.replace(/[\u201C\u201D]/g, '"').replace(/[\u2018\u2019]/g, "'");
  s = s.replace(/,\s*,/g, ",");
  s = s.replace(/,\s*([}\]])/g, "$1");
  return s;
}


// ============================================================
// EXTRACT PHOTOS — обходим массив "photos" и берём верхнеуровневые объекты
// ============================================================

function extractPhotos(raw) {
  const photosIdx = raw.indexOf('"photos"');
  if (photosIdx === -1) return [];

  const arrStart = raw.indexOf("[", photosIdx);
  if (arrStart === -1) return [];

  const photos = [];
  let depth = 0;
  let objStart = -1;
  let inString = false;
  let escape = false;

  for (let i = arrStart + 1; i < raw.length; i++) {
    const ch = raw[i];

    if (escape) { escape = false; continue; }
    if (ch === "\\") { escape = true; continue; }
    if (ch === '"') { inString = !inString; continue; }
    if (inString) continue;

    if (ch === "{" || ch === "[") {
      if (depth === 0 && ch === "{") objStart = i;
      depth++;
    } else if (ch === "}" || ch === "]") {
      depth--;
      if (depth === 0 && objStart !== -1) {
        photos.push(raw.slice(objStart, i + 1));
        objStart = -1;
      }
      if (depth < 0) break; // конец массива photos
    }
  }
  return photos;
}


// ============================================================
// MAIN
// ============================================================

const files = readdirSync(DIR).filter(f => f.endsWith(".json"));
console.log(`Файлов: ${files.length}\n`);

let totalChunks = 0;
let ok = 0;
let failed = 0;

for (const f of files) {
  const src = join(DIR, f);
  console.log(`→ ${f}`);

  const raw = sanitize(readFileSync(src, "utf-8"));
  const chunks = extractPhotos(raw);

  console.log(`  найдено объектов: ${chunks.length}`);
  totalChunks += chunks.length;

  for (let i = 0; i < chunks.length; i++) {
    const chunk = chunks[i];
    let parsed;

    try {
      parsed = JSON.parse(chunk);
    } catch (e) {
      try {
        parsed = JSON.parse(jsonrepair(chunk));
      } catch (e2) {
        console.log(`    [${i}] ✗ ${e2.message.slice(0, 70)}`);
        failed++;
        continue;
      }
    }

    const name = (parsed.file_name || `block_${f.replace(".json", "")}_${i}.json`)
      .replace(/\.jpg$/i, ".json");

    writeFileSync(join(OUT, name), JSON.stringify(parsed, null, 2), "utf-8");
    console.log(`    [${i}] → ${name}`);
    ok++;
  }
}

console.log(`\n=== ИТОГО ===`);
console.log(`Найдено объектов: ${totalChunks}`);
console.log(`Сохранено:        ${ok}`);
console.log(`Провалено:        ${failed}`);
console.log(`Папка:            ${OUT}`);