/**
 * pipeline.mjs — полный пайплайн: split → postprocess → per-photo compare.
 *
 * Использование:
 *   node tools/pipeline.mjs --v1 <dir> --v2 <dir> [options]
 *
 * Опции:
 *   --v1 <dir>          папка с сырыми V1 JSON
 *   --v2 <dir>          папка с сырыми V2 JSON
 *   --out <dir>         рабочая папка (default: tmp/pipeline-<ts>)
 *   --json <file>       экспорт полного diff в JSON
 *   --top <N>           top-N в отчётах (default: 30)
 *   --verbose           все paths, не только top-N
 *   --keep-temp         не удалять промежуточные папки
 *   --skip-split        пропустить split (папки v1-split/v2-split уже есть)
 *   --skip-postprocess  пропустить postprocess (папки corrected уже есть)
 *
 * Логика:
 *   1. Split обе папки
 *   2. Postprocess обе папки
 *   3. Индексирование по file_name
 *   4. Сравнение ТОЛЬКО на пересечении (одинаковые file_name)
 *   5. Агрегация метрик по path
 *   6. Вердикт + JSON
 */

import { readFileSync, writeFileSync, readdirSync, existsSync, mkdirSync, rmSync } from "fs";
import { join, basename, dirname } from "path";
import { spawnSync } from "child_process";
import { fileURLToPath } from "url";

const __filename = fileURLToPath(import.meta.url);
const toolsDir = dirname(__filename);


/* ============================================================
 * CLI
 * ============================================================ */
function parseArgs(args) {
  const out = {
    v1: null, v2: null, outDir: null, jsonOut: null,
    verbose: false, top: 30, keepTemp: false,
    skipSplit: false, skipPostprocess: false,
  };
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (a === "--v1") out.v1 = args[++i];
    else if (a === "--v2") out.v2 = args[++i];
    else if (a === "--out") out.outDir = args[++i];
    else if (a === "--json") out.jsonOut = args[++i];
    else if (a === "--top") out.top = parseInt(args[++i], 10);
    else if (a === "--verbose") out.verbose = true;
    else if (a === "--keep-temp") out.keepTemp = true;
    else if (a === "--skip-split") out.skipSplit = true;
    else if (a === "--skip-postprocess") out.skipPostprocess = true;
  }
  return out;
}

const args = parseArgs(process.argv.slice(2));
if (!args.v1 || !args.v2) {
  console.error("Usage: node tools/pipeline.mjs --v1 <dir> --v2 <dir> [options]");
  console.error("Options: --out <dir> | --json <file> | --top <N> | --verbose | --keep-temp");
  console.error("         --skip-split | --skip-postprocess");
  process.exit(1);
}


/* ============================================================
 * HELPERS
 * ============================================================ */
function pad(s, n) { return String(s ?? "").padEnd(n, " "); }
function padL(s, n) { return String(s ?? "").padStart(n, " "); }
function pct(x) { return ((x || 0) * 100).toFixed(1) + "%"; }
function dInt(a, b) { const d = (b || 0) - (a || 0); return d === 0 ? "=" : (d > 0 ? `+${d}` : `${d}`); }
function dNum(a, b, dec = 2) { const d = (b || 0) - (a || 0); return Math.abs(d) < 1e-9 ? "=" : (d > 0 ? `+${d.toFixed(dec)}` : `${d.toFixed(dec)}`); }

function runNode(script, scriptArgs) {
  const r = spawnSync("node", [script, ...scriptArgs], { stdio: "inherit", cwd: process.cwd() });
  if (r.status !== 0) throw new Error(`${basename(script)} exited with code ${r.status}`);
}


/* ============================================================
 * DISCOVERY / EXTRACTION — как в report.mjs
 * ============================================================ */
const MAX_DEPTH = 8;

function discoverLeafPaths(obj, prefix = "", depth = 0, out = new Set()) {
  if (depth > MAX_DEPTH || obj == null || typeof obj !== "object") return out;
  if (Array.isArray(obj)) {
    if (obj.length === 0) return out;
    const first = obj[0];
    if (first == null || typeof first !== "object") {
      if (prefix) out.add(prefix);
      return out;
    }
    const inner = prefix.endsWith("[]") ? prefix : prefix + "[]";
    discoverLeafPaths(first, inner, depth + 1, out);
    return out;
  }
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k;
    if (v == null) continue;
    if (Array.isArray(v)) {
      if (v.length === 0) continue;
      const first = v[0];
      if (first == null || typeof first !== "object") out.add(p);
      else discoverLeafPaths(first, p + "[]", depth + 1, out);
    } else if (typeof v === "object") {
      discoverLeafPaths(v, p, depth + 1, out);
    } else {
      out.add(p);
    }
  }
  return out;
}

function extractValues(obj, path) {
  if (!obj || !path) return [];
  const parts = path.split(".");
  let results = [obj];
  for (const part of parts) {
    const next = [];
    const arrMatch = part.match(/^(\w+)\[\]$/);
    for (const cur of results) {
      if (cur == null) continue;
      if (arrMatch) {
        const arr = cur[arrMatch[1]];
        if (Array.isArray(arr)) next.push(...arr);
      } else {
        next.push(cur[part]);
      }
    }
    results = next;
  }
  const out = [];
  for (const v of results) {
    if (v == null) continue;
    if (Array.isArray(v)) {
      for (const x of v) if (x != null && typeof x !== "object") out.push(x);
    } else if (typeof v !== "object") {
      out.push(v);
    }
  }
  return out;
}


/* ============================================================
 * CLASSIFIER
 * ============================================================ */
function classifyField(valuesMap) {
  const total = [...valuesMap.values()].reduce((s, v) => s + v, 0);
  const unique = valuesMap.size;
  if (total === 0 || unique === 0) return "empty";
  const uniqueRatio = unique / total;
  const topCount = Math.max(...valuesMap.values());
  const topRatio = topCount / total;
  if (unique <= 2) return "sparse";
  if (uniqueRatio > 0.7 && unique > 30) return "free_text";
  if (topRatio >= 0.05 && unique <= 100) return "categorical";
  return "mixed";
}

const TYPE_RANK = { "empty": 0, "sparse": 1, "free_text": 2, "mixed": 3, "categorical": 4 };
function typeRank(t) { return TYPE_RANK[t] ?? 0; }


/* ============================================================
 * INDEX — собрать все фотки по file_name
 * ============================================================ */
function indexByFileName(dir) {
  const map = new Map();
  if (!existsSync(dir)) return map;
  const files = readdirSync(dir).filter(f => f.endsWith(".json"));
  for (const f of files) {
    let doc;
    try { doc = JSON.parse(readFileSync(join(dir, f), "utf-8")); }
    catch { continue; }
    const photos = Array.isArray(doc) ? doc : (Array.isArray(doc.photos) ? doc.photos : [doc]);
    for (const photo of photos) {
      if (!photo || typeof photo !== "object") continue;
      const raw = photo.file_name;
      const name = raw ? String(raw).replace(/\.[^.]+$/, "") : basename(f, ".json");
      if (!map.has(name)) map.set(name, photo);
      else map.set(name + "__dup", photo); // дубли не теряем
    }
  }
  return map;
}


/* ============================================================
 * MAIN
 * ============================================================ */
const ts = new Date().toISOString().replace(/[:.]/g, "-").slice(0, 19);
const outDir = args.outDir || `tmp/pipeline-${ts}`;
if (!existsSync(outDir)) mkdirSync(outDir, { recursive: true });

const v1Split = join(outDir, "v1-split");
const v2Split = join(outDir, "v2-split");
const v1Corr = join(outDir, "v1-corrected");
const v2Corr = join(outDir, "v2-corrected");

console.log(`\n========================================`);
console.log(`PIPELINE: ${args.v1}  VS  ${args.v2}`);
console.log(`========================================`);
console.log(`Out: ${outDir}`);
console.log(``);

// --- Phase 1: split ---
if (!args.skipSplit) {
  console.log(`\n[1/4] SPLIT V1`);
  runNode(join(toolsDir, "split-jsons.mjs"), [args.v1, v1Split]);
  console.log(`\n[1/4] SPLIT V2`);
  runNode(join(toolsDir, "split-jsons.mjs"), [args.v2, v2Split]);
}

// --- Phase 2: postprocess ---
if (!args.skipPostprocess) {
  console.log(`\n[2/4] POSTPROCESS V1`);
  runNode(join(toolsDir, "postprocess.mjs"), [v1Split, v1Corr]);
  console.log(`\n[2/4] POSTPROCESS V2`);
  runNode(join(toolsDir, "postprocess.mjs"), [v2Split, v2Corr]);
}

// --- Phase 3: index ---
console.log(`\n[3/4] INDEX`);
const v1Docs = indexByFileName(v1Corr);
const v2Docs = indexByFileName(v2Corr);

console.log(`  V1 indexed: ${v1Docs.size}`);
console.log(`  V2 indexed: ${v2Docs.size}`);

// --- Phase 4: compare на пересечении ---
console.log(`\n[4/4] COMPARE`);
const v1Names = new Set(v1Docs.keys());
const v2Names = new Set(v2Docs.keys());
const intersection = [...v1Names].filter(n => v2Names.has(n)).sort();
const v1Only = [...v1Names].filter(n => !v2Names.has(n)).sort();
const v2Only = [...v2Names].filter(n => !v1Names.has(n)).sort();

console.log(`  intersection: ${intersection.length}`);
console.log(`  only in V1:   ${v1Only.length}`);
console.log(`  only in V2:   ${v2Only.length}`);

if (intersection.length === 0) {
  console.error(`\n✗ Пустое пересечение — сравнивать нечего.`);
  process.exit(1);
}

// Все уникальные paths по обоим корпусам
const allPaths = new Set();
for (const name of intersection) {
  for (const p of discoverLeafPaths(v1Docs.get(name))) allPaths.add(p);
  for (const p of discoverLeafPaths(v2Docs.get(name))) allPaths.add(p);
}
console.log(`  unique paths: ${allPaths.size}`);

// Per-path агрегация
const pathStats = new Map();
for (const p of allPaths) {
  pathStats.set(p, {
    path: p,
    photosV1: 0, photosV2: 0, photosChanged: 0,
    valuesV1: new Map(), valuesV2: new Map(),
  });
}

let totalChanges = 0;
const perPhotoChanged = [];

for (const name of intersection) {
  const p1 = v1Docs.get(name);
  const p2 = v2Docs.get(name);
  let changedInPhoto = 0;

  for (const path of allPaths) {
    const v1vals = extractValues(p1, path);
    const v2vals = extractValues(p2, path);
    const stats = pathStats.get(path);

    if (v1vals.length > 0) stats.photosV1++;
    if (v2vals.length > 0) stats.photosV2++;

    const same = JSON.stringify(v1vals) === JSON.stringify(v2vals);
    if (!same) {
      stats.photosChanged++;
      changedInPhoto++;
    }

    for (const v of v1vals) stats.valuesV1.set(v, (stats.valuesV1.get(v) || 0) + 1);
    for (const v of v2vals) stats.valuesV2.set(v, (stats.valuesV2.get(v) || 0) + 1);
  }

  totalChanges += changedInPhoto;
  perPhotoChanged.push({ name, changed: changedInPhoto });
}

// Классификация + coverage
const N = intersection.length;
for (const stats of pathStats.values()) {
  stats.typeV1 = classifyField(stats.valuesV1);
  stats.typeV2 = classifyField(stats.valuesV2);
  stats.covV1 = stats.photosV1 / N;
  stats.covV2 = stats.photosV2 / N;
  stats.covDelta = stats.covV2 - stats.covV1;
  stats.uniqueV1 = stats.valuesV1.size;
  stats.uniqueV2 = stats.valuesV2.size;
  stats.changedRatio = stats.photosChanged / N;
  stats.typeDelta = typeRank(stats.typeV2) - typeRank(stats.typeV1);
}


/* ============================================================
 * REPORT
 * ============================================================ */
console.log(`\n\n========================================`);
console.log(`КОРПУС`);
console.log(`========================================`);
console.log(`  V1 photos:            ${v1Docs.size}`);
console.log(`  V2 photos:            ${v2Docs.size}`);
console.log(`  Intersection (same):  ${intersection.length}`);
console.log(`  Only in V1:           ${v1Only.length}`);
console.log(`  Only in V2:           ${v2Only.length}`);
console.log(`  Всего путей:          ${allPaths.size}`);

// Per-photo changes
perPhotoChanged.sort((a, b) => b.changed - a.changed);
const avgChanged = (totalChanges / N).toFixed(1);
const maxChanged = perPhotoChanged[0]?.changed || 0;
const minChanged = perPhotoChanged[perPhotoChanged.length - 1]?.changed || 0;
const identCount = perPhotoChanged.filter(p => p.changed === 0).length;

console.log(`\n--- PER-PHOTO CHANGES (на пересечении) ---`);
console.log(`  Всего изменений:      ${totalChanges}`);
console.log(`  Среднее на фото:      ${avgChanged}`);
console.log(`  Мин / Макс:           ${minChanged} / ${maxChanged}`);
console.log(`  Идентичных фото:      ${identCount}  (${pct(identCount / N)})`);

// TOP changed photos
console.log(`\n--- TOP-10 САМЫХ ИЗМЕНИВШИХСЯ ФОТО ---`);
for (const p of perPhotoChanged.slice(0, 10)) {
  console.log(`  ${padL(p.changed, 4)} изменений  ${p.name}`);
}


/* ============================================================
 * FIELD TYPE FLIPS
 * ============================================================ */
const improved = [...pathStats.values()]
  .filter(s => s.typeDelta > 0)
  .sort((a, b) => b.typeDelta - a.typeDelta || b.covDelta - a.covDelta);

const regressed = [...pathStats.values()]
  .filter(s => s.typeDelta < 0)
  .sort((a, b) => a.typeDelta - b.typeDelta || a.covDelta - b.covDelta);

const TOP = args.verbose ? 9999 : args.top;

console.log(`\n\n========================================`);
console.log(`FIELD TYPE FLIPS`);
console.log(`========================================`);

console.log(`\n--- ⬆️  УЛУЧШИЛОСЬ (${improved.length}) ---`);
for (const s of improved.slice(0, TOP)) {
  console.log(`  [${s.typeV1} → ${s.typeV2}]  ${s.path}`);
  console.log(`    cov: ${pct(s.covV1)} → ${pct(s.covV2)} (${dNum(s.covDelta * 100, 0, 1)}pp)  |  unique: ${s.uniqueV1} → ${s.uniqueV2}`);
}
if (improved.length > TOP) console.log(`  ... ещё ${improved.length - TOP}`);

console.log(`\n--- ⬇️  УХУДШИЛОСЬ (${regressed.length}) ---`);
for (const s of regressed.slice(0, TOP)) {
  console.log(`  [${s.typeV1} → ${s.typeV2}]  ${s.path}`);
  console.log(`    cov: ${pct(s.covV1)} → ${pct(s.covV2)} (${dNum(s.covDelta * 100, 0, 1)}pp)  |  unique: ${s.uniqueV1} → ${s.uniqueV2}`);
}
if (regressed.length > TOP) console.log(`  ... ещё ${regressed.length - TOP}`);


/* ============================================================
 * STRUCTURAL REGRESSIONS
 * ============================================================ */
const IMPORTANT = [
  /line_analysis/, /visual_strategy/, /color_analysis/, /surface_analysis/,
  /movement_analysis/, /silhouette_analysis/, /garment\.construction/,
  /garment\.appearance/, /garment\.identification/, /gender_coding/, /outfit_formula/,
];
const structural = [...pathStats.values()]
  .filter(s => s.typeDelta < 0 && s.covDelta < -0.02 && IMPORTANT.some(re => re.test(s.path)))
  .sort((a, b) => a.covDelta - b.covDelta);

console.log(`\n\n========================================`);
console.log(`⚠️  СТРУКТУРНЫЕ РЕГРЕССИИ (${structural.length})`);
console.log(`========================================`);
if (!structural.length) console.log(`  (нет)`);
else for (const s of structural.slice(0, TOP)) {
  console.log(`  [${s.typeV1} → ${s.typeV2}]  ${s.path}`);
  console.log(`    cov: ${pct(s.covV1)} → ${pct(s.covV2)} (${dNum(s.covDelta * 100, 0, 1)}pp)  |  unique: ${s.uniqueV1} → ${s.uniqueV2}`);
}


/* ============================================================
 * STABLE FIELDS (не меняются вообще)
 * ============================================================ */
const stableFields = [...pathStats.values()]
  .filter(s => s.photosChanged === 0 && s.photosV1 === N && s.photosV2 === N)
  .sort((a, b) => b.uniqueV1 - a.uniqueV1);

console.log(`\n\n========================================`);
console.log(`СТАБИЛЬНЫЕ ПОЛЯ (не меняются между версиями)`);
console.log(`========================================`);
console.log(`  найдено: ${stableFields.length}`);
for (const s of stableFields.slice(0, TOP)) {
  console.log(`  [${s.typeV1}]  ${s.path}  (unique=${s.uniqueV1}, cov=${pct(s.covV1)})`);
}


/* ============================================================
 * AGGREGATE
 * ============================================================ */
function countByType(stats, key) {
  const out = { empty: 0, sparse: 0, free_text: 0, mixed: 0, categorical: 0 };
  for (const s of stats) out[s[key]] = (out[s[key]] || 0) + 1;
  return out;
}
const allStats = [...pathStats.values()];
const typeDistV1 = countByType(allStats, "typeV1");
const typeDistV2 = countByType(allStats, "typeV2");

const categoricalV1 = typeDistV1.categorical;
const categoricalV2 = typeDistV2.categorical;
const freeTextV1 = typeDistV1.free_text;
const freeTextV2 = typeDistV2.free_text;

// Course readiness на пересечении
function readiness(dist) {
  return dist.categorical - dist.free_text - Math.floor(dist.sparse / 2);
}
const readinessV1 = readiness(typeDistV1);
const readinessV2 = readiness(typeDistV2);

console.log(`\n\n========================================`);
console.log(`FIELD TYPE DISTRIBUTION (на пересечении)`);
console.log(`========================================`);
console.log(`${pad("type", 16)} ${padL("V1", 8)} ${padL("V2", 8)} ${padL("Δ", 8)}`);
for (const t of ["categorical", "mixed", "free_text", "sparse", "empty"]) {
  console.log(`${pad(t, 16)} ${padL(typeDistV1[t], 8)} ${padL(typeDistV2[t], 8)} ${padL(dInt(typeDistV1[t], typeDistV2[t]), 8)}`);
}

console.log(`\nCourse readiness:   V1=${readinessV1}  V2=${readinessV2}  (${dInt(readinessV1, readinessV2)})`);


/* ============================================================
 * VERDICT
 * ============================================================ */
const structuralCount = structural.length;

const criteria = [
  { name: "categorical",        v1: categoricalV1, v2: categoricalV2, better: "more" },
  { name: "free_text",          v1: freeTextV1,    v2: freeTextV2,    better: "less" },
  { name: "course_readiness",   v1: readinessV1,   v2: readinessV2,   better: "more" },
  { name: "improved_fields",    v1: 0,             v2: improved.length, better: "more" },
  { name: "regressed_fields", v1: 0, v2: regressed.length, better: "less" },
  { name: "structural_regress", v1: 0,             v2: structuralCount, better: "less" },
];

let winsV1 = 0, winsV2 = 0;
console.log(`\n\n========================================`);
console.log(`ИТОГОВЫЙ ВЕРДИКТ`);
console.log(`========================================`);
console.log(`${pad("критерий", 24)} ${padL("V1", 10)} ${padL("V2", 10)} ${padL("winner", 8)}`);
console.log(`${"-".repeat(24)} ${"-".repeat(10)} ${"-".repeat(10)} ${"-".repeat(8)}`);

for (const c of criteria) {
  let w;
  if (c.v1 === c.v2) w = "=";
  else if (c.better === "more") w = c.v2 > c.v1 ? "V2" : "V1";
  else w = c.v2 < c.v1 ? "V2" : "V1";
  if (w === "V1") winsV1++;
  if (w === "V2") winsV2++;
  console.log(`${pad(c.name, 24)} ${padL(c.v1, 10)} ${padL(c.v2, 10)} ${padL(w, 8)}`);
}

console.log(``);
if (winsV2 > winsV1) console.log(`✅ ПОБЕДИТЕЛЬ: V2  (${winsV2} : ${winsV1})`);
else if (winsV1 > winsV2) console.log(`✅ ПОБЕДИТЕЛЬ: V1  (${winsV1} : ${winsV2})`);
else console.log(`⚖️  НИЧЬЯ  (${winsV1} : ${winsV2})`);


/* ============================================================
 * JSON EXPORT
 * ============================================================ */
if (args.jsonOut) {
  const pathArr = [...pathStats.values()].map(s => ({
    path: s.path,
    typeV1: s.typeV1, typeV2: s.typeV2, typeDelta: s.typeDelta,
    covV1: +s.covV1.toFixed(4), covV2: +s.covV2.toFixed(4), covDelta: +s.covDelta.toFixed(4),
    uniqueV1: s.uniqueV1, uniqueV2: s.uniqueV2,
    photosV1: s.photosV1, photosV2: s.photosV2, photosChanged: s.photosChanged,
    topValuesV1: Object.fromEntries([...s.valuesV1.entries()].sort((a, b) => b[1] - a[1]).slice(0, 20)),
    topValuesV2: Object.fromEntries([...s.valuesV2.entries()].sort((a, b) => b[1] - a[1]).slice(0, 20)),
  }));

  const out = {
    _meta: {
      v1: args.v1, v2: args.v2,
      photosV1: v1Docs.size, photosV2: v2Docs.size,
      intersection: intersection.length,
      v1OnlyCount: v1Only.length, v2OnlyCount: v2Only.length,
      totalPaths: allPaths.size,
      totalChanges, avgChanged: +avgChanged,
      typeDistribution: { v1: typeDistV1, v2: typeDistV2 },
      courseReadiness: { v1: readinessV1, v2: readinessV2 },
      verdict: winsV2 > winsV1 ? "v2" : (winsV1 > winsV2 ? "v1" : "tie"),
      score: { v1: winsV1, v2: winsV2 },
    },
    paths: pathArr,
    improvedPaths: improved.map(s => s.path),
    regressedPaths: regressed.map(s => s.path),
    structuralRegressions: structural.map(s => s.path),
    stablePaths: stableFields.map(s => s.path),
    v1OnlyPhotos: v1Only,
    v2OnlyPhotos: v2Only,
    topChangedPhotos: perPhotoChanged.slice(0, 50),
  };

  writeFileSync(args.jsonOut, JSON.stringify(out, null, 2), "utf-8");
  console.log(`\nJSON diff: ${args.jsonOut}`);
}


/* ============================================================
 * CLEANUP
 * ============================================================ */
if (!args.keepTemp) {
  // оставляем — пусть пользователь сам решит
  console.log(`\nПромежуточные папки сохранены в: ${outDir}`);
  console.log(`(добавь --keep-temp чтобы скрыть это сообщение)`);
}