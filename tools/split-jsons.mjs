/**
 * split-jsons.mjs — разбивает файлы с JSON на отдельные объекты (v4).
 *
 * v4:
 *   - ПОРЯДОК: сначала ищем массив фоток внутри объекта, потом isPhotoObject
 *   - isPhotoObject более строгий (file_name + структурный маркер)
 *   - subjects/photo_aspects на верхнем уровне = это фотка, не обёртка
 */

import { readFileSync, writeFileSync, readdirSync, statSync, mkdirSync, existsSync } from "fs";
import { join, basename, relative, dirname } from "path";
import { createHash } from "crypto";
import { parse as parseJsonc } from "jsonc-parser";

const args = process.argv.slice(2);
const inputDir = args[0];
const outputDir = args[1];

if (!inputDir || !outputDir) {
  console.error("Usage: node tools/split-jsons.mjs <input-dir> <output-dir> [options]");
  process.exit(1);
}

function argAfter(name) {
  const i = args.indexOf(name);
  return i !== -1 ? args[i + 1] : null;
}
const RECURSIVE = args.includes("--recursive");
const DRY_RUN = args.includes("--dry-run");
const NAME_FROM = argAfter("--name-from") || "file_name";
const DEDUP_MODE = argAfter("--dedup") || "name";


// ============================================================
// TOKENIZER
// ============================================================

function extractTopLevelObjects(text) {
  const objects = [];
  let skipped = 0;
  let i = 0;
  const n = text.length;

  while (i < n) {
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
          try { objects.push(JSON.parse(chunk)); } catch { skipped++; }
          i++; break;
        }
      }
      i++;
    }
  }

  return { objects, skipped };
}


// ============================================================
// PHOTO DETECTION
// ============================================================

// Явные ключи обёртки
const WRAPPER_KEYS = new Set(["photos", "items", "entries", "records", "list", "batch", "chunk"]);

// Элемент массива — это фотка?
function isPhotoItem(x) {
  if (!x || typeof x !== "object" || Array.isArray(x)) return false;
  const hasFileName = typeof x.file_name === "string" && x.file_name.length > 0;
  const hasPhotoAspects = x.photo_aspects !== undefined;
  const hasSubjects = Array.isArray(x.subjects);
  const hasSchema = x.schema_version !== undefined;

  if (hasFileName) return true;
  if (hasPhotoAspects && hasSchema) return true;
  if (hasPhotoAspects && hasSubjects) return true;
  return false;
}

// Сам объект — это фотка (а не обёртка)?
function isPhotoObject(obj) {
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) return false;
  const hasFileName = typeof obj.file_name === "string" && obj.file_name.length > 0;
  const hasPhotoAspects = obj.photo_aspects !== undefined;
  const hasSubjects = Array.isArray(obj.subjects);
  const hasOutfitAnalysis = obj.outfit_visual_analysis !== undefined;

  // file_name + хотя бы один структурный маркер
  if (hasFileName && (hasPhotoAspects || hasSubjects || hasOutfitAnalysis)) return true;
  // photo_aspects + subjects — тоже точно фотка
  if (hasPhotoAspects && hasSubjects) return true;

  return false;
}


// ============================================================
// NORMALIZE
// ============================================================

function normalizeParsed(parsed) {
  // 1. Массив на верхнем уровне
  if (Array.isArray(parsed)) {
    const photoItems = parsed.filter(isPhotoItem);
    if (photoItems.length > 0) {
      return { strategy: "json-array", objects: photoItems, skipped: 0 };
    }
    return { strategy: "json-array-no-photos", objects: [], skipped: 0 };
  }

  if (!parsed || typeof parsed !== "object") {
    return { strategy: "json-primitive", objects: [], skipped: 0 };
  }

  const keys = Object.keys(parsed);

  // 2. ПОРЯДОК ВАЖЕН: сначала ищем массив фоток ВНУТРИ объекта
  //    (даже если сам объект имеет schema_version и т.п.)

  // 2a. Приоритет — массив под ключом-обёрткой
  for (const k of keys) {
    if (!WRAPPER_KEYS.has(k.toLowerCase())) continue;
    const v = parsed[k];
    if (Array.isArray(v) && v.length > 0) {
      const photoItems = v.filter(isPhotoItem);
      if (photoItems.length > 0) {
        return {
          strategy: "json-wrapped-array",
          objects: photoItems,
          skipped: 0,
          wrapperKey: k,
          extraKeys: keys.filter(x => x !== k),
        };
      }
    }
  }

  // 2b. Иначе — ищем любой массив с фотками внутри
  for (const k of keys) {
    const v = parsed[k];
    if (Array.isArray(v) && v.length > 0) {
      const photoItems = v.filter(isPhotoItem);
      if (photoItems.length > 0) {
        return {
          strategy: "json-wrapped-array",
          objects: photoItems,
          skipped: 0,
          wrapperKey: k,
          extraKeys: keys.filter(x => x !== k),
        };
      }
    }
  }

  // 3. Только теперь — если сам объект похож на фотку
  if (isPhotoObject(parsed)) {
    return {
      strategy: "json-object",
      objects: [parsed],
      skipped: 0,
      topKeys: keys.slice(0, 5),
    };
  }

  // 4. Одиночный объект без явных photo-маркеров
  return {
    strategy: "json-object-unknown",
    objects: [parsed],
    skipped: 0,
    topKeys: keys,
  };
}


// ============================================================
// PARSE FILE
// ============================================================

function parseFileContent(raw) {
  try {
    const parsed = JSON.parse(raw);
    return normalizeParsed(parsed);
  } catch {}

  try {
    const errors = [];
    const parsed = parseJsonc(raw, errors, {
      allowTrailingComma: true,
      disallowComments: false,
    });
    if (errors.length === 0 && parsed !== undefined) {
      const r = normalizeParsed(parsed);
      r.strategy = "jsonc-" + r.strategy.replace(/^json-/, "");
      return r;
    }
  } catch {}

  const r = extractTopLevelObjects(raw);
  return { strategy: "tokenizer", objects: r.objects, skipped: r.skipped };
}


// ============================================================
// NAME
// ============================================================

function extractNameFromObj(obj, fieldPath) {
  if (!obj || typeof obj !== "object") return null;
  const parts = fieldPath.split(".");
  let cur = obj;
  for (const p of parts) {
    if (cur == null) return null;
    cur = cur[p];
  }
  if (typeof cur !== "string" || !cur.trim()) return null;

  let name = cur.trim();
  name = name.split("/").pop().split("\\").pop();
  name = name.replace(/\.[a-zA-Z0-9]+$/, "");
  name = name.replace(/[^\w\-]/g, "_");
  name = name.replace(/^_+|_+$/g, "");
  return name || null;
}


// ============================================================
// COLLECT FILES
// ============================================================

function collectJsonFiles(dir, recursive = false, acc = []) {
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    const st = statSync(full);
    if (st.isDirectory()) {
      if (recursive) collectJsonFiles(full, recursive, acc);
    } else if (entry.toLowerCase().endsWith(".json")) {
      acc.push(full);
    }
  }
  return acc;
}

const inputFiles = collectJsonFiles(inputDir, RECURSIVE);


// ============================================================
// MAIN
// ============================================================

console.log(`========================================`);
console.log(`SPLIT JSONS v4`);
console.log(`========================================`);
console.log(`Вход:      ${inputDir}`);
console.log(`Выход:     ${outputDir}`);
console.log(`Recursive: ${RECURSIVE}`);
console.log(`Name from: ${NAME_FROM}`);
console.log(`Dedup:     ${DEDUP_MODE}`);
console.log(`Dry-run:   ${DRY_RUN}`);
console.log(`Файлов:    ${inputFiles.length}`);
console.log(``);

if (!DRY_RUN && !existsSync(outputDir)) mkdirSync(outputDir, { recursive: true });

const seen = new Set();
const usedNames = new Set();
let totalFiles = 0;
let totalObjects = 0;
let totalSaved = 0;
let totalDropped = 0;
let brokenFiles = 0;
let byTokenizer = 0;
let byJsonParse = 0;

const stats = {};

for (const inFile of inputFiles) {
  const relPath = relative(inputDir, inFile);
  const dirPart = dirname(relPath);
  const baseName = basename(inFile, ".json");
  totalFiles++;

  let raw;
  try {
    raw = readFileSync(inFile, "utf-8");
  } catch (e) {
    console.error(`✗ ${relPath} — read error: ${e.message}`);
    brokenFiles++;
    continue;
  }

  const result = parseFileContent(raw);
  const { strategy, objects, skipped } = result;
  stats[strategy] = (stats[strategy] || 0) + 1;

  if (strategy.includes("tokenizer")) byTokenizer++;
  else byJsonParse++;

  console.log(`→ ${relPath}`);
  console.log(`  ${strategy}  objects: ${objects.length}${skipped ? `  skipped: ${skipped}` : ""}`);
  if (result.wrapperKey) {
    console.log(`  wrapper: "${result.wrapperKey}"  extra keys: ${result.extraKeys?.length || 0}`);
  }
  if (strategy === "json-object-unknown" && result.topKeys) {
    const shown = result.topKeys.slice(0, 8);
    const more = result.topKeys.length > 8 ? `, ... (+${result.topKeys.length - 8})` : "";
    console.log(`  ⚠ неопознанный объект, keys: ${shown.join(", ")}${more}`);
  }

  if (!objects.length) {
    totalDropped++;
    continue;
  }

  totalObjects += objects.length;

  const targetDir = RECURSIVE && dirPart && dirPart !== "."
    ? join(outputDir, dirPart)
    : outputDir;
  if (!DRY_RUN && !existsSync(targetDir)) mkdirSync(targetDir, { recursive: true });

  for (let i = 0; i < objects.length; i++) {
    const obj = objects[i];

    // dedup
    if (DEDUP_MODE === "sha1") {
      let hash;
      try { hash = createHash("sha1").update(JSON.stringify(obj)).digest("hex"); }
      catch { totalDropped++; continue; }
      if (seen.has(hash)) { totalDropped++; continue; }
      seen.add(hash);
    } else if (DEDUP_MODE === "name") {
      const n = extractNameFromObj(obj, NAME_FROM);
      if (n) {
        if (seen.has(n)) { totalDropped++; continue; }
        seen.add(n);
      }
    }

    // имя
    const fromField = extractNameFromObj(obj, NAME_FROM);
    let name;
    if (fromField) {
      name = fromField;
    } else {
      name = objects.length === 1
        ? baseName
        : `${baseName}-${String(i + 1).padStart(4, "0")}`;
    }

    let candidate = name;
    let suffix = 2;
    while (usedNames.has(candidate)) {
      candidate = `${name}-${suffix}`;
      suffix++;
    }
    usedNames.add(candidate);

    const outFile = join(targetDir, `${candidate}.json`);

    if (!DRY_RUN) {
      try { writeFileSync(outFile, JSON.stringify(obj, null, 2), "utf-8"); }
      catch (e) { console.error(`  ✗ write: ${e.message}`); totalDropped++; continue; }
    }
    totalSaved++;
  }
}


// ============================================================
// SUMMARY
// ============================================================

console.log(``);
console.log(`========================================`);
console.log(`ИТОГИ`);
console.log(`========================================`);
console.log(`Файлов:                 ${totalFiles}`);
console.log(`  JSON.parse/jsonc:     ${byJsonParse}`);
console.log(`  tokenizer:            ${byTokenizer}`);
console.log(`  битых:                ${brokenFiles}`);
console.log(`Объектов найдено:       ${totalObjects}`);
console.log(`Уникальных сохранено:   ${totalSaved}`);
console.log(`Пропущено (dedup):      ${totalDropped}`);
console.log(``);
console.log(`Стратегии:`);
for (const [k, v] of Object.entries(stats).sort((a, b) => b[1] - a[1])) {
  console.log(`  ${k}: ${v}`);
}

if (DRY_RUN) console.log(`\n⚠ DRY-RUN — файлы НЕ записаны.`);