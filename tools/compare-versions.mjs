/**
 * compare-versions.mjs — сравнение двух report.json (v2).
 *
 * v2:
 *   - УБРАН total_score из вердикта (награждает за free_text, не релевантен)
 *   - ДОБАВЛЕНА метрика course_readiness = categorical + ready_paths − free_text
 *   - Вердикт по 6 критериям вместо 4
 *   - Отдельный отчёт по СТРУКТУРНЫМ регрессиям (visual_strategy, line_analysis и т.д.)
 *   - Предупреждение, если разное число фото
 */

import { readFileSync, writeFileSync } from "fs";

const args = process.argv.slice(2);
const v1Path = args[0];
const v2Path = args[1];

if (!v1Path || !v2Path) {
  console.error("Usage: node tools/compare-versions.mjs <report-v1.json> <report-v2.json> [options]");
  console.error("Options:");
  console.error("  --json <file>   экспорт diff в JSON");
  console.error("  --top <N>       сколько top-delta показать (default 20)");
  console.error("  --verbose       показать все пути");
  process.exit(1);
}

function argAfter(name) {
  const i = args.indexOf(name);
  return i !== -1 ? args[i + 1] : null;
}
const JSON_OUT = argAfter("--json");
const TOP_N = parseInt(argAfter("--top") || "20", 10);
const VERBOSE = args.includes("--verbose");

const v1 = JSON.parse(readFileSync(v1Path, "utf-8"));
const v2 = JSON.parse(readFileSync(v2Path, "utf-8"));

/* ============================================================
 * HELPERS
 * ============================================================ */
function pad(s, n) { return String(s ?? "").padEnd(n, " "); }
function padL(s, n) { return String(s ?? "").padStart(n, " "); }
function pct(x) { return ((x || 0) * 100).toFixed(1) + "%"; }

function dNum(v1, v2, decimals = 2) {
  const d = (v2 || 0) - (v1 || 0);
  if (Math.abs(d) < 1e-9) return "=";
  const sign = d > 0 ? "+" : "";
  return `${sign}${d.toFixed(decimals)}`;
}

function dInt(v1, v2) {
  const d = (v2 || 0) - (v1 || 0);
  if (d === 0) return "=";
  const sign = d > 0 ? "+" : "";
  return `${sign}${d}`;
}

const TYPE_RANK = {
  "empty": 0,
  "sparse": 1,
  "free_text": 2,
  "mixed": 3,
  "categorical": 4,
};
function typeRank(t) { return TYPE_RANK[t] ?? 0; }

/* ============================================================
 * 1. META
 * ============================================================ */
console.log(`\n========================================`);
console.log(`СРАВНЕНИЕ ДВУХ ВЕРСИЙ (v2)`);
console.log(`========================================`);
console.log(`V1:  ${v1Path}`);
console.log(`V2:  ${v2Path}`);
console.log(``);

const m1 = v1._meta || {};
const m2 = v2._meta || {};

console.log(`--- МЕТАДАННЫЕ ---`);
console.log(`${pad("метрика", 22)} ${padL("V1", 10)} ${padL("V2", 10)} ${padL("Δ", 10)}`);
console.log(`${pad("files", 22)} ${padL(m1.files ?? "?", 10)} ${padL(m2.files ?? "?", 10)} ${padL(dInt(m1.files, m2.files), 10)}`);
console.log(`${pad("totalPhotos", 22)} ${padL(m1.totalPhotos ?? "?", 10)} ${padL(m2.totalPhotos ?? "?", 10)} ${padL(dInt(m1.totalPhotos, m2.totalPhotos), 10)}`);
console.log(`${pad("brokenFiles", 22)} ${padL(m1.brokenFiles ?? "?", 10)} ${padL(m2.brokenFiles ?? "?", 10)} ${padL(dInt(m1.brokenFiles, m2.brokenFiles), 10)}`);
console.log(`${pad("emptyFiles", 22)} ${padL(m1.emptyFiles ?? "?", 10)} ${padL(m2.emptyFiles ?? "?", 10)} ${padL(dInt(m1.emptyFiles, m2.emptyFiles), 10)}`);
console.log(`${pad("uniquePaths", 22)} ${padL(m1.uniquePaths ?? "?", 10)} ${padL(m2.uniquePaths ?? "?", 10)} ${padL(dInt(m1.uniquePaths, m2.uniquePaths), 10)}`);

// ПРЕДУПРЕЖДЕНИЕ: разное число фото
const photosMatch = (m1.totalPhotos ?? 0) === (m2.totalPhotos ?? 0);
if (!photosMatch) {
  console.log(``);
  console.log(`⚠️  ВНИМАНИЕ: разное число фото в двух отчётах!`);
  console.log(`   V1: ${m1.totalPhotos}  V2: ${m2.totalPhotos}`);
  console.log(`   Сравнение метрик может быть некорректным.`);
  console.log(`   Проверь, что оба отчёта сгенерированы на одном корпусе.`);
  console.log(``);
}

/* ============================================================
 * 2. FIELD TYPE SUMMARY
 * ============================================================ */
console.log(`\n--- FIELD TYPE DISTRIBUTION ---`);
const f1 = v1.field_type_summary || {};
const f2 = v2.field_type_summary || {};
console.log(`${pad("type", 22)} ${padL("V1", 10)} ${padL("V2", 10)} ${padL("Δ", 10)}`);
for (const t of ["categorical", "mixed", "free_text", "sparse", "empty"]) {
  console.log(`${pad(t, 22)} ${padL(f1[t] ?? 0, 10)} ${padL(f2[t] ?? 0, 10)} ${padL(dInt(f1[t], f2[t]), 10)}`);
}

/* ============================================================
 * 3. COURSE READINESS — главная новая метрика
 * ============================================================ */
function calcCourseReadiness(fieldSummary, topics) {
  const categorical = fieldSummary.categorical || 0;
  const free_text = fieldSummary.free_text || 0;
  const sparse = fieldSummary.sparse || 0;
  const ready = Object.values(topics || {}).reduce((s, t) => s + (t.readyPaths || 0), 0);
  // Формула: категориальные + ready_paths − free_text − половина sparse
  return categorical + ready - free_text - Math.floor(sparse / 2);
}

const cr1 = calcCourseReadiness(f1, v1.topics);
const cr2 = calcCourseReadiness(f2, v2.topics);
const ready1 = Object.values(v1.topics || {}).reduce((s, t) => s + (t.readyPaths || 0), 0);
const ready2 = Object.values(v2.topics || {}).reduce((s, t) => s + (t.readyPaths || 0), 0);

console.log(`\n--- COURSE READINESS ---`);
console.log(`   Формула: categorical + ready_paths − free_text − floor(sparse/2)`);
console.log(`${pad("метрика", 22)} ${padL("V1", 10)} ${padL("V2", 10)} ${padL("Δ", 10)}`);
console.log(`${pad("categorical", 22)} ${padL(f1.categorical ?? 0, 10)} ${padL(f2.categorical ?? 0, 10)} ${padL(dInt(f1.categorical, f2.categorical), 10)}`);
console.log(`${pad("ready_paths", 22)} ${padL(ready1, 10)} ${padL(ready2, 10)} ${padL(dInt(ready1, ready2), 10)}`);
console.log(`${pad("− free_text", 22)} ${padL(-(f1.free_text ?? 0), 10)} ${padL(-(f2.free_text ?? 0), 10)} ${padL(dInt(-(f1.free_text ?? 0), -(f2.free_text ?? 0)), 10)}`);
console.log(`${pad("− floor(sparse/2)", 22)} ${padL(-Math.floor((f1.sparse ?? 0) / 2), 10)} ${padL(-Math.floor((f2.sparse ?? 0) / 2), 10)} ${padL(dInt(-Math.floor((f1.sparse ?? 0) / 2), -Math.floor((f2.sparse ?? 0) / 2)), 10)}`);
console.log(`${pad("= READINESS", 22)} ${padL(cr1, 10)} ${padL(cr2, 10)} ${padL(dInt(cr1, cr2), 10)}`);

/* ============================================================
 * 4. TOPICS
 * ============================================================ */
console.log(`\n--- ТОПИКИ (по readyPaths, потом по categorical) ---`);

const allTopics = new Set([
  ...Object.keys(v1.topics || {}),
  ...Object.keys(v2.topics || {}),
]);

const topicRows = [];
for (const topic of allTopics) {
  const t1 = v1.topics?.[topic] || {};
  const t2 = v2.topics?.[topic] || {};
  topicRows.push({
    topic,
    pathCount: [t1.pathCount || 0, t2.pathCount || 0],
    categorical: [t1.categoricalPaths || 0, t2.categoricalPaths || 0],
    ready: [t1.readyPaths || 0, t2.readyPaths || 0],
    rich: [t1.richPaths || 0, t2.richPaths || 0],
    score: [t1.totalScore || 0, t2.totalScore || 0],
  });
}
topicRows.sort((a, b) => {
  const dReady = (b.ready[1] - b.ready[0]) - (a.ready[1] - a.ready[0]);
  if (dReady !== 0) return dReady;
  return (b.categorical[1] - b.categorical[0]) - (a.categorical[1] - a.categorical[0]);
});

console.log(`${pad("topic", 22)} ${padL("paths", 12)} ${padL("cat", 10)} ${padL("ready", 12)} ${padL("rich", 12)}`);
for (const r of topicRows) {
  const paths = `${r.pathCount[0]}→${r.pathCount[1]}`;
  const cat = `${r.categorical[0]}→${r.categorical[1]}`;
  const ready = `${r.ready[0]}→${r.ready[1]}`;
  const rich = `${r.rich[0]}→${r.rich[1]}`;
  const mark = (r.ready[1] - r.ready[0]) > 0 ? " ✅" : ((r.ready[1] - r.ready[0]) < 0 ? " ❌" : "  ");
  console.log(`${pad(r.topic, 22)} ${padL(paths, 12)} ${padL(cat, 10)} ${padL(ready, 12)} ${padL(rich, 12)}${mark}`);
}

/* ============================================================
 * 5. PATHS
 * ============================================================ */
const p1 = v1.paths || {};
const p2 = v2.paths || {};

const allPaths = new Set([...Object.keys(p1), ...Object.keys(p2)]);
const v1Only = [];
const v2Only = [];
const both = [];

for (const path of allPaths) {
  if (p1[path] && !p2[path]) v1Only.push(path);
  else if (!p1[path] && p2[path]) v2Only.push(path);
  else both.push(path);
}

const compared = both.map(path => {
  const a = p1[path];
  const b = p2[path];
  return {
    path,
    topic: b.topic || a.topic,
    typeV1: a.field_type,
    typeV2: b.field_type,
    typeDelta: typeRank(b.field_type) - typeRank(a.field_type),
    covV1: a.coverage || 0,
    covV2: b.coverage || 0,
    covDelta: (b.coverage || 0) - (a.coverage || 0),
    uniqV1: a.unique || 0,
    uniqV2: b.unique || 0,
    uniqDelta: (b.unique || 0) - (a.unique || 0),
    scoreV1: a.score || 0,
    scoreV2: b.score || 0,
    scoreDelta: (b.score || 0) - (a.score || 0),
  };
});

/* ============================================================
 * 6. STRUCTURAL REGRESSIONS — важные поля, которые V2 потерял
 * ============================================================ */
// Паттерны важных полей — если V2 их потерял, это серьёзно
const IMPORTANT_PATTERNS = [
  /line_analysis/,
  /visual_strategy/,
  /color_analysis/,
  /surface_analysis/,
  /movement_analysis/,
  /silhouette_analysis/,
  /garment\.construction/,
  /garment\.appearance/,
  /garment\.identification/,
  /gender_coding/,
  /outfit_formula/,
];

const structuralRegressions = compared.filter(c =>
  c.typeDelta < 0 &&
  c.covDelta < -0.01 &&
  IMPORTANT_PATTERNS.some(re => re.test(c.path))
);

if (structuralRegressions.length) {
  console.log(`\n--- ⚠️ СТРУКТУРНЫЕ РЕГРЕССИИ (V2 потерял важные поля) ---`);
  for (const c of structuralRegressions.slice(0, VERBOSE ? structuralRegressions.length : TOP_N)) {
    console.log(`  [${c.typeV1} → ${c.typeV2}]  ${c.path}`);
    console.log(`    coverage: ${pct(c.covV1)} → ${pct(c.covV2)}  (${dNum(c.covDelta * 100, 0, 1)}pp)  |  unique: ${dInt(c.uniqV1, c.uniqV2)}`);
  }
  if (!VERBOSE && structuralRegressions.length > TOP_N) console.log(`  ... ещё ${structuralRegressions.length - TOP_N}`);
}

/* ============================================================
 * 7. FIELD TYPE FLIPS
 * ============================================================ */
const flipsUp = compared
  .filter(c => c.typeDelta > 0)
  .sort((a, b) => b.typeDelta - a.typeDelta || b.scoreDelta - a.scoreDelta);
const flipsDown = compared
  .filter(c => c.typeDelta < 0)
  .sort((a, b) => a.typeDelta - b.typeDelta || a.scoreDelta - b.scoreDelta);

if (flipsUp.length) {
  console.log(`\n--- FIELD TYPE УЛУЧШИЛСЯ (${flipsUp.length}) ---`);
  for (const c of flipsUp.slice(0, VERBOSE ? flipsUp.length : TOP_N)) {
    console.log(`  [${c.typeV1} → ${c.typeV2}]  ${c.path}`);
    console.log(`    coverage: ${pct(c.covV1)} → ${pct(c.covV2)}  |  unique: ${dInt(c.uniqV1, c.uniqV2)}  |  score: ${dNum(c.scoreV1, c.scoreV2)}`);
  }
}

if (flipsDown.length) {
  console.log(`\n--- FIELD TYPE УХУДШИЛСЯ (${flipsDown.length}) ---`);
  for (const c of flipsDown.slice(0, VERBOSE ? flipsDown.length : TOP_N)) {
    console.log(`  [${c.typeV1} → ${c.typeV2}]  ${c.path}`);
    console.log(`    coverage: ${pct(c.covV1)} → ${pct(c.covV2)}  |  unique: ${dInt(c.uniqV1, c.uniqV2)}  |  score: ${dNum(c.scoreV1, c.scoreV2)}`);
  }
}

/* ============================================================
 * 8. V1-ONLY / V2-ONLY
 * ============================================================ */
if (v1Only.length) {
  console.log(`\n--- PATHS ТОЛЬКО В V1 (${v1Only.length}) ---`);
  console.log(`    (V2 перестал их генерить)`);
  for (const path of v1Only.slice(0, VERBOSE ? v1Only.length : TOP_N)) {
    const a = p1[path];
    console.log(`  [${a.field_type}, score=${(a.score || 0).toFixed(2)}, cov=${pct(a.coverage)}]  ${path}`);
  }
}

if (v2Only.length) {
  console.log(`\n--- PATHS ТОЛЬКО В V2 (${v2Only.length}) ---`);
  console.log(`    (новые поля)`);
  for (const path of v2Only.slice(0, VERBOSE ? v2Only.length : TOP_N)) {
    const b = p2[path];
    console.log(`  [${b.field_type}, score=${(b.score || 0).toFixed(2)}, cov=${pct(b.coverage)}]  ${path}`);
  }
}

/* ============================================================
 * 9. ВЕРДИКТ
 * ============================================================ */
console.log(`\n========================================`);
console.log(`ИТОГОВЫЙ ВЕРДИКТ`);
console.log(`========================================`);

// Критерии: (name, v1, v2, moreIsBetter)
const criteria = [
  { name: "course_readiness",  v1: cr1,           v2: cr2,           moreIsBetter: true },
  { name: "categorical",       v1: f1.categorical ?? 0, v2: f2.categorical ?? 0, moreIsBetter: true },
  { name: "ready_paths",       v1: ready1,        v2: ready2,        moreIsBetter: true },
  { name: "free_text",         v1: f1.free_text ?? 0, v2: f2.free_text ?? 0, moreIsBetter: false },
  { name: "sparse",            v1: f1.sparse ?? 0, v2: f2.sparse ?? 0, moreIsBetter: false },
  { name: "structural_regressions", v1: 0, v2: structuralRegressions.length, moreIsBetter: false },
];

let winsV1 = 0, winsV2 = 0;
console.log(`${pad("критерий", 26)} ${padL("V1", 12)} ${padL("V2", 12)} ${padL("winner", 10)}`);
console.log(`${"-".repeat(26)} ${"-".repeat(12)} ${"-".repeat(12)} ${"-".repeat(10)}`);

for (const c of criteria) {
  let winner;
  if (c.v1 === c.v2) {
    winner = "=";
  } else if (c.moreIsBetter) {
    winner = c.v2 > c.v1 ? "V2" : "V1";
  } else {
    winner = c.v2 < c.v1 ? "V2" : "V1";
  }
  if (winner === "V1") winsV1++;
  if (winner === "V2") winsV2++;

  console.log(`${pad(c.name, 26)} ${padL(c.v1, 12)} ${padL(c.v2, 12)} ${padL(winner, 10)}`);
}

console.log(``);
if (!photosMatch) {
  console.log(`⚠️  Вердикт ненадёжен: разное число фото (${m1.totalPhotos} vs ${m2.totalPhotos}).`);
  console.log(`   Сначала выясни, почему разошлись корпуса.`);
  console.log(``);
}

if (winsV2 > winsV1) {
  console.log(`✅ ПОБЕДИТЕЛЬ: V2  (${winsV2} : ${winsV1})`);
} else if (winsV1 > winsV2) {
  console.log(`✅ ПОБЕДИТЕЛЬ: V1  (${winsV1} : ${winsV2})`);
} else {
  console.log(`⚖️  НИЧЬЯ  (${winsV1} : ${winsV2}) — сравни вручную`);
}

/* ============================================================
 * 10. JSON EXPORT
 * ============================================================ */
if (JSON_OUT) {
  const out = {
    _meta: {
      v1: { path: v1Path, files: m1.files, photos: m1.totalPhotos },
      v2: { path: v2Path, files: m2.files, photos: m2.totalPhotos },
      photosMatch,
      course_readiness: { v1: cr1, v2: cr2, delta: cr2 - cr1 },
      verdict: winsV2 > winsV1 ? "v2" : (winsV1 > winsV2 ? "v1" : "tie"),
      score: { v1: winsV1, v2: winsV2 },
    },
    criteria,
    field_type_summary: { v1: f1, v2: f2 },
    topics: topicRows,
    structural_regressions: structuralRegressions.map(c => ({
      path: c.path,
      type: [c.typeV1, c.typeV2],
      coverage: [c.covV1, c.covV2, c.covDelta],
      unique: [c.uniqV1, c.uniqV2, c.uniqDelta],
    })),
    paths_improved: compared
      .filter(c => c.scoreDelta > 0.1)
      .sort((a, b) => b.scoreDelta - a.scoreDelta)
      .map(c => ({
        path: c.path,
        score: [c.scoreV1, c.scoreV2, c.scoreDelta],
        coverage: [c.covV1, c.covV2, c.covDelta],
        unique: [c.uniqV1, c.uniqV2, c.uniqDelta],
        type: [c.typeV1, c.typeV2],
      })),
    paths_regressed: compared
      .filter(c => c.scoreDelta < -0.1)
      .sort((a, b) => a.scoreDelta - b.scoreDelta)
      .map(c => ({
        path: c.path,
        score: [c.scoreV1, c.scoreV2, c.scoreDelta],
        coverage: [c.covV1, c.covV2, c.covDelta],
        unique: [c.uniqV1, c.uniqV2, c.uniqDelta],
        type: [c.typeV1, c.typeV2],
      })),
    field_type_flips: {
      up: flipsUp.map(c => ({ path: c.path, from: c.typeV1, to: c.typeV2 })),
      down: flipsDown.map(c => ({ path: c.path, from: c.typeV1, to: c.typeV2 })),
    },
    paths_v1_only: v1Only,
    paths_v2_only: v2Only,
  };
  writeFileSync(JSON_OUT, JSON.stringify(out, null, 2), "utf-8");
  console.log(`\nJSON diff: ${JSON_OUT}`);
}