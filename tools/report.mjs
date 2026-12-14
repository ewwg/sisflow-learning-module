/**
 * report.mjs — инвентаризация датасета для построения курсов (v3).
 *
 * Изменения v3:
 *   - classifier: free_text / categorical / mixed / sparse / empty
 *   - MANUAL_TOPICS + MANUAL_TOPIC_PATTERNS для явных имён групп
 */

import { readFileSync, readdirSync, writeFileSync } from "fs";
import { join } from "path";

const args = process.argv.slice(2);
const dirArg = args[0];

if (!dirArg) {
  console.error("Usage: node tools/report.mjs <dir> [options]");
  console.error("Options:");
  console.error("  --grep <substr>       фильтр путей по подстроке");
  console.error("  --topic <name>        только указанный topic");
  console.error("  --type <type>         только field_type: categorical|mixed|free_text|sparse");
  console.error("  --min-coverage <0..1> минимальный coverage");
  console.error("  --min-unique <N>      минимум уникальных значений");
  console.error("  --json <file>         экспорт в JSON");
  console.error("  --verbose             больше данных");
  process.exit(1);
}

function argAfter(name) {
  const i = args.indexOf(name);
  return i !== -1 ? args[i + 1] : null;
}
const GREP = argAfter("--grep");
const TOPIC = argAfter("--topic");
const TYPE_FILTER = argAfter("--type");
const MIN_COVERAGE = parseFloat(argAfter("--min-coverage") || "0");
const MIN_UNIQUE = parseInt(argAfter("--min-unique") || "1", 10);
const JSON_OUT = argAfter("--json");
const VERBOSE = args.includes("--verbose");

const DIR = dirArg;
const MAX_DEPTH = 8;


// ============================================================
// MANUAL_TOPICS — явное имя группы для ключевых путей
// ============================================================
const MANUAL_TOPICS = {
  "outfit_visual_analysis.key_fashion_terms":         "kft",
  "outfit_visual_analysis.silhouette_relationship":   "silhouette",
  "outfit_visual_analysis.color_relationship":        "color",
  "outfit_visual_analysis.texture_relationship":      "material",
  "outfit_visual_analysis.volume_relationship":       "silhouette",
  "outfit_visual_analysis.layer_relationship":        "silhouette",
  "outfit_visual_language.style_identity":            "language",
  "outfit_visual_language.silhouette_logic":          "language",
  "outfit_visual_language.attention_flow":            "language",
  "outfit_visual_language.balance_analysis":          "language",
  "outfit_formula.silhouette_shape":                  "shape",
  "outfit_formula.formula":                           "formula",
};

const MANUAL_TOPIC_PATTERNS = [
  { re: /^subjects\[\]\.person\.body_visual_analysis\.visible_contours$/, topic: "body_contours" },
  { re: /^subjects\[\]\.person\.body_visual_analysis\.visible_lines$/,    topic: "body_contours" },
  { re: /^subjects\[\]\.person\.silhouette_analysis\./,                  topic: "person_silhouette" },
  { re: /^subjects\[\]\.garment\.line_analysis\./,                       topic: "line" },
  { re: /^subjects\[\]\.garment\.construction\./,                        topic: "construction" },
  { re: /^subjects\[\]\.garment\.appearance\./,                          topic: "appearance" },
  { re: /^subjects\[\]\.garment\.color_analysis\./,                      topic: "color" },
  { re: /^subjects\[\]\.garment\.surface_analysis\./,                    topic: "material" },
  { re: /^subjects\[\]\.garment\.movement_analysis\./,                   topic: "movement" },
  { re: /^subjects\[\]\.garment\.design_details$/,                       topic: "details" },
  { re: /^gender_coding\./,                                              topic: "gender" },
  { re: /^photo_aspects\./,                                              topic: "photo" },
];


// ============================================================
// DISCOVERY
// ============================================================

function discoverLeafPaths(obj, prefix = "", depth = 0, out = new Set()) {
  if (depth > MAX_DEPTH) return out;
  if (obj == null || typeof obj !== "object") return out;

  if (Array.isArray(obj)) {
    if (obj.length === 0) return out;
    const first = obj[0];
    if (first == null || typeof first !== "object") {
      if (prefix) out.add(prefix);
      return out;
    }
    const innerPrefix = prefix.endsWith("[]") ? prefix : prefix + "[]";
    discoverLeafPaths(first, innerPrefix, depth + 1, out);
    return out;
  }

  for (const [key, val] of Object.entries(obj)) {
    const path = prefix ? `${prefix}.${key}` : key;
    if (val == null) continue;
    if (Array.isArray(val)) {
      if (val.length === 0) continue;
      const first = val[0];
      if (first == null || typeof first !== "object") {
        out.add(path);
      } else {
        discoverLeafPaths(first, path + "[]", depth + 1, out);
      }
    } else if (typeof val === "object") {
      discoverLeafPaths(val, path, depth + 1, out);
    } else {
      out.add(path);
    }
  }
  return out;
}


// ============================================================
// EXTRACTION
// ============================================================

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


// ============================================================
// METRICS
// ============================================================

function bump(map, key) {
  if (key === undefined || key === null || key === "") return;
  const k = String(key);
  if (k === "not applicable" || k === "n/a" || k === "none") return;
  map.set(k, (map.get(k) || 0) + 1);
}

function shannon(map) {
  const total = [...map.values()].reduce((s, v) => s + v, 0);
  if (!total) return 0;
  let h = 0;
  for (const v of map.values()) {
    const p = v / total;
    if (p > 0) h -= p * Math.log2(p);
  }
  return h;
}

function normalizedEntropy(map) {
  const unique = map.size;
  if (unique <= 1) return 0;
  const h = shannon(map);
  const maxH = Math.log2(unique);
  return maxH > 0 ? h / maxH : 0;
}

function computeScore(stats, totalPhotos) {
  if (!totalPhotos) return 0;
  const coverage = stats.photosWithValue / totalPhotos;
  const unique = stats.values.size;
  const ne = normalizedEntropy(stats.values);
  return coverage * Math.log2(unique + 1) * ne;
}


// ============================================================
// CLASSIFIER: free_text / categorical / mixed / sparse / empty
// ============================================================

function classifyField(stats) {
  const total = stats.totalValues || 0;
  const unique = stats.values.size || 0;
  if (total === 0 || unique === 0) return "empty";

  const uniqueRatio = unique / total;
  const topCount = Math.max(...stats.values.values());
  const topRatio = topCount / total;

  if (unique <= 2) return "sparse";
  if (uniqueRatio > 0.7 && unique > 30) return "free_text";
  if (topRatio >= 0.05 && unique <= 100) return "categorical";
  return "mixed";
}

const FIELD_TYPE_BADGE = {
  "categorical": "✅ categorical",
  "mixed":       "⚠️  mixed",
  "free_text":   "❌ free_text",
  "sparse":      "❌ sparse",
  "empty":       "   empty",
};


// ============================================================
// TOPIC WORD EXTRACTION
// ============================================================

function tokenizePath(path) {
  return path
    .replace(/\[\]/g, ".")
    .split(/[.\-_]/)
    .flatMap(s => s.split(/(?=[A-Z])/))
    .map(s => s.toLowerCase())
    .filter(s => s.length >= 3);
}


// ============================================================
// MAIN: LOAD & AGGREGATE
// ============================================================

const pathStats = new Map();
let totalPhotos = 0;
let brokenFiles = 0;
let emptyFiles = 0;

const files = readdirSync(DIR).filter(x => x.endsWith(".json"));

for (const f of files) {
  let doc;
  try {
    doc = JSON.parse(readFileSync(join(DIR, f), "utf-8"));
  } catch (e) {
    console.error(`✗ ${f}: ${e.message}`);
    brokenFiles++;
    continue;
  }
  const photos = Array.isArray(doc) ? doc : (Array.isArray(doc.photos) ? doc.photos : [doc]);
  if (!photos.length) { emptyFiles++; continue; }

  for (const photo of photos) {
    if (!photo || typeof photo !== "object") continue;
    totalPhotos++;

    const paths = discoverLeafPaths(photo);
    for (const p of paths) {
      if (!pathStats.has(p)) {
        pathStats.set(p, { photosWithValue: 0, totalValues: 0, values: new Map() });
      }
      const stats = pathStats.get(p);
      const values = extractValues(photo, p);
      if (values.length === 0) continue;
      stats.photosWithValue++;
      stats.totalValues += values.length;
      for (const v of values) bump(stats.values, v);
    }
  }
}


// ============================================================
// BUILD PATH LIST
// ============================================================

let paths = [...pathStats.entries()].map(([path, stats]) => {
  const p = {
    path,
    ...stats,
    coverage: totalPhotos ? stats.photosWithValue / totalPhotos : 0,
    unique: stats.values.size,
    score: computeScore(stats, totalPhotos),
  };
  p.field_type = classifyField(p);
  return p;
});

if (GREP) {
  const g = GREP.toLowerCase();
  paths = paths.filter(p => p.path.toLowerCase().includes(g));
}
if (MIN_COVERAGE > 0) paths = paths.filter(p => p.coverage >= MIN_COVERAGE);
if (MIN_UNIQUE > 1) paths = paths.filter(p => p.unique >= MIN_UNIQUE);
if (TYPE_FILTER) paths = paths.filter(p => p.field_type === TYPE_FILTER);

paths.sort((a, b) => b.score - a.score);


// ============================================================
// TOPIC GROUPING
// ============================================================

const wordCount = new Map();
for (const p of paths) {
  const tokens = new Set(tokenizePath(p.path));
  for (const t of tokens) wordCount.set(t, (wordCount.get(t) || 0) + 1);
}

const STOP_WORDS = new Set([
  "subjects", "photo", "aspects", "value", "info",
  "the", "and", "with", "garment", "person", "subject",
]);

const topicWords = [...wordCount.entries()]
  .filter(([w, c]) => c >= 2 && !STOP_WORDS.has(w))
  .sort((a, b) => b[1] - a[1])
  .slice(0, 40)
  .map(([w]) => w);
const topicSet = new Set(topicWords);

function assignTopic(path) {
  if (MANUAL_TOPICS[path]) return MANUAL_TOPICS[path];
  for (const p of MANUAL_TOPIC_PATTERNS) {
    if (p.re.test(path)) return p.topic;
  }
  const tokens = tokenizePath(path);
  let best = null;
  let bestLen = 0;
  for (const t of tokens) {
    if (topicSet.has(t) && t.length > bestLen) { best = t; bestLen = t.length; }
  }
  return best || "(other)";
}

for (const p of paths) p.topic = assignTopic(p.path);


// ============================================================
// TOPIC STATS
// ============================================================

const topicStats = new Map();
for (const p of paths) {
  if (!topicStats.has(p.topic)) {
    topicStats.set(p.topic, { paths: [], avgCoverage: 0, avgUnique: 0, totalScore: 0 });
  }
  const ts = topicStats.get(p.topic);
  ts.paths.push(p);
  ts.totalScore += p.score;
}

for (const [topic, ts] of topicStats) {
  ts.avgCoverage = ts.paths.reduce((s, p) => s + p.coverage, 0) / ts.paths.length;
  ts.avgUnique = ts.paths.reduce((s, p) => s + p.unique, 0) / ts.paths.length;
  ts.pathCount = ts.paths.length;
  ts.readyPaths = ts.paths.filter(p => p.score >= 0.8 && p.coverage >= 0.5 && p.field_type === "categorical").length;
  ts.richPaths = ts.paths.filter(p => p.unique >= 5 && p.coverage >= 0.3).length;
  ts.categoricalPaths = ts.paths.filter(p => p.field_type === "categorical").length;
}


// ============================================================
// OUTPUT HELPERS
// ============================================================

function pad(s, n) { return String(s).padEnd(n, " "); }
function padL(s, n) { return String(s).padStart(n, " "); }
function pct(x) { return (x * 100).toFixed(1) + "%"; }
function bar(x, width = 20) {
  const filled = Math.round(Math.max(0, Math.min(1, x)) * width);
  return "█".repeat(filled) + "░".repeat(width - filled);
}

console.log(`\n========================================`);
console.log(`ИНВЕНТАРИЗАЦИЯ ДАТАСЕТА (v3)`);
console.log(`========================================`);
console.log(`Папка:              ${DIR}`);
console.log(`Файлов:             ${files.length}`);
console.log(`Фото:               ${totalPhotos}`);
console.log(`Битых:              ${brokenFiles}`);
console.log(`Пустых:             ${emptyFiles}`);
console.log(`Уникальных путей:   ${pathStats.size}`);
console.log(`После фильтров:     ${paths.length}`);
if (GREP) console.log(`grep:               "${GREP}"`);
if (TOPIC) console.log(`topic:              "${TOPIC}"`);
if (TYPE_FILTER) console.log(`type:               "${TYPE_FILTER}"`);
if (MIN_COVERAGE > 0) console.log(`min-coverage:       ${MIN_COVERAGE}`);
if (MIN_UNIQUE > 1) console.log(`min-unique:         ${MIN_UNIQUE}`);


// ============================================================
// TOPIC CANDIDATES
// ============================================================

console.log(`\n\n========================================`);
console.log(`КАНДИДАТЫ В КУРСЫ (auto-grouped by topic)`);
console.log(`========================================`);
console.log(``);
console.log(`  ${pad("topic", 22)} ${pad("путей", 6)} ${pad("cat", 5)} ${pad("cov", 8)} ${pad("uniq", 7)} ${pad("ready", 6)} ${pad("rich", 6)}  score`);
console.log(`  ${"─".repeat(22)} ${"─".repeat(6)} ${"─".repeat(5)} ${"─".repeat(8)} ${"─".repeat(7)} ${"─".repeat(6)} ${"─".repeat(6)}  ─────`);

const sortedTopics = [...topicStats.entries()]
  .filter(([t, ts]) => ts.pathCount >= 2)
  .sort((a, b) => b[1].totalScore - a[1].totalScore);

for (const [topic, ts] of sortedTopics) {
  const mark = ts.readyPaths >= 2 ? "✅" : (ts.richPaths >= 2 ? "⚠️ " : "  ");
  console.log(`${mark} ${pad(topic, 22)} ${pad(ts.pathCount, 6)} ${pad(ts.categoricalPaths, 5)} ${pad(pct(ts.avgCoverage), 8)} ${pad(ts.avgUnique.toFixed(1), 7)} ${pad(ts.readyPaths, 6)} ${pad(ts.richPaths, 6)}  ${ts.totalScore.toFixed(2)}`);
}


// ============================================================
// TOP-30 PATHS BY SCORE
// ============================================================

console.log(`\n\n========================================`);
console.log(`TOP-30 PATHS BY SCORE`);
console.log(`========================================`);
console.log(`Легенда: ✅ categorical — годится в курс`);
console.log(`         ⚠️  mixed       — может годиться, надо смотреть`);
console.log(`         ❌ free_text   — не годится (уникальные строки)`);
console.log(`         ❌ sparse      — не годится (одно значение доминирует)`);
console.log(``);

const topPaths = TOPIC ? paths.filter(p => p.topic === TOPIC) : paths;

for (const p of topPaths.slice(0, 30)) {
  const badge = FIELD_TYPE_BADGE[p.field_type] || p.field_type;
  console.log(`\n[${p.score.toFixed(2)}] [${badge}] ${p.path}`);
  console.log(`   coverage: ${pct(p.coverage)}  (${p.photosWithValue}/${totalPhotos})  |  unique: ${p.unique}  |  topic: ${p.topic}`);
  const topVals = [...p.values.entries()].sort((a, b) => b[1] - a[1]).slice(0, 8);
  const valsStr = topVals.map(([k, v]) => `${k}(${v})`).join(", ");
  console.log(`   top: ${valsStr}`);
  if (p.unique > 8 && VERBOSE) console.log(`   (ещё ${p.unique - 8} значений)`);
}


// ============================================================
// DEEP DIVE
// ============================================================

if (TOPIC || GREP || TYPE_FILTER) {
  console.log(`\n\n========================================`);
  console.log(`DEEP DIVE`);
  console.log(`========================================`);

  for (const p of topPaths) {
    const badge = FIELD_TYPE_BADGE[p.field_type] || p.field_type;
    console.log(`\n── ${p.path}`);
    console.log(`   type:     [${badge}]`);
    console.log(`   score:    ${p.score.toFixed(3)}`);
    console.log(`   coverage: ${pct(p.coverage)}  (${p.photosWithValue}/${totalPhotos})`);
    console.log(`   values:   ${p.totalValues} всего, ${p.unique} уникальных`);
    console.log(`   entropy:  ${normalizedEntropy(p.values).toFixed(3)}`);
    console.log(`   topic:    ${p.topic}`);

    const sorted = [...p.values.entries()].sort((a, b) => b[1] - a[1]);
    const limit = VERBOSE ? 50 : 20;
    console.log(`   распределение (top-${limit}):`);
    const maxCount = sorted[0]?.[1] || 1;
    for (const [k, v] of sorted.slice(0, limit)) {
      console.log(`     ${padL(v, 4)}  ${bar(v / maxCount, 20)}  ${k}`);
    }
    if (sorted.length > limit) console.log(`     ... ещё ${sorted.length - limit} значений`);
  }
}


// ============================================================
// CATEGORICAL FIELDS READY FOR COURSES
// ============================================================

if (!TOPIC && !GREP && !TYPE_FILTER) {
  const categoricalReady = paths
    .filter(p => p.field_type === "categorical" && p.coverage >= 0.5 && p.unique >= 4)
    .slice(0, 40);

  console.log(`\n\n========================================`);
  console.log(`ГОТОВЫЕ КУРСОВЫЕ ПОЛЯ (categorical, coverage ≥ 50%)`);
  console.log(`========================================`);
  console.log(``);

  for (const p of categoricalReady) {
    const sorted = [...p.values.entries()].sort((a, b) => b[1] - a[1]);
    const top3 = sorted.slice(0, 3).map(([k, v]) => `${k}(${v})`).join(", ");
    console.log(`[${p.score.toFixed(2)}] ${p.path}`);
    console.log(`   cov: ${pct(p.coverage)}  unique: ${p.unique}  topic: ${p.topic}`);
    console.log(`   top: ${top3}`);
  }
}


// ============================================================
// RARE-BUT-RICH
// ============================================================

if (!TOPIC && !GREP && !TYPE_FILTER) {
  const rarePaths = [...pathStats.entries()]
    .map(([path, stats]) => ({
      path,
      ...stats,
      coverage: totalPhotos ? stats.photosWithValue / totalPhotos : 0,
      unique: stats.values.size,
    }))
    .filter(p => p.unique >= 3 && p.coverage < 0.3 && p.coverage > 0)
    .sort((a, b) => b.unique - a.unique)
    .slice(0, 20);

  console.log(`\n\n========================================`);
  console.log(`РЕДКИЕ, НО РАЗНООБРАЗНЫЕ (future courses?)`);
  console.log(`========================================`);
  console.log(`coverage < 30% и unique >= 3 — данные копятся\n`);

  for (const p of rarePaths) {
    const topVals = [...p.values.entries()].sort((a, b) => b[1] - a[1]).slice(0, 5);
    const valsStr = topVals.map(([k, v]) => `${k}(${v})`).join(", ");
    console.log(`[${pct(p.coverage)}]  ${p.path}`);
    console.log(`         unique=${p.unique}  top: ${valsStr}`);
  }
}


// ============================================================
// JSON EXPORT
// ============================================================

if (JSON_OUT) {
  const out = {
    _meta: {
      dir: DIR,
      files: files.length,
      totalPhotos,
      brokenFiles,
      emptyFiles,
      uniquePaths: pathStats.size,
    },
    field_type_summary: {
      categorical: paths.filter(p => p.field_type === "categorical").length,
      mixed:       paths.filter(p => p.field_type === "mixed").length,
      free_text:   paths.filter(p => p.field_type === "free_text").length,
      sparse:      paths.filter(p => p.field_type === "sparse").length,
      empty:       paths.filter(p => p.field_type === "empty").length,
    },
    topics: {},
    paths: {},
  };

  for (const [topic, ts] of sortedTopics) {
    out.topics[topic] = {
      pathCount: ts.pathCount,
      categoricalPaths: ts.categoricalPaths,
      avgCoverage: +ts.avgCoverage.toFixed(4),
      avgUnique: +ts.avgUnique.toFixed(2),
      readyPaths: ts.readyPaths,
      richPaths: ts.richPaths,
      totalScore: +ts.totalScore.toFixed(3),
      paths: ts.paths.map(p => p.path),
    };
  }

  for (const p of paths) {
    out.paths[p.path] = {
      topic: p.topic,
      field_type: p.field_type,
      coverage: +p.coverage.toFixed(4),
      photosWithValue: p.photosWithValue,
      totalValues: p.totalValues,
      unique: p.unique,
      entropy: +normalizedEntropy(p.values).toFixed(4),
      score: +p.score.toFixed(4),
      values: Object.fromEntries(
        [...p.values.entries()].sort((a, b) => b[1] - a[1])
      ),
    };
  }

  writeFileSync(JSON_OUT, JSON.stringify(out, null, 2), "utf-8");
  console.log(`\nJSON: ${JSON_OUT}`);
}