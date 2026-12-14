#!/usr/bin/env node
// Usage:
//   node tools/build-concept-index.mjs <dir> [--out file.json]

import fs from "node:fs";
import path from "node:path";
import { normalize } from "./normalize.mjs";

const args = process.argv.slice(2);
if (args.length === 0) {
    console.error("usage: node tools/build-concept-index.mjs <dir> [--out file.json]");
    process.exit(2);
}

let inputDir = null;
let outFile = "learning/concept-index.json";
for (let i = 0; i < args.length; i++) {
    if (args[i] === "--out") outFile = args[++i];
    else if (!inputDir) inputDir = args[i];
}

if (!fs.existsSync(inputDir)) {
    console.error(`папка не найдена: ${inputDir}`);
    process.exit(2);
}

// ─── утилиты ──────────────────────────────────────────

function addValue(set, conceptId, value) {
    if (value == null) return;
    if (Array.isArray(value)) {
        for (const v of value) addValue(set, conceptId, v);
        return;
    }
    const raw = String(value).trim();
    if (!raw) return;
    if (raw === "unknown" || raw === "not_applicable" || raw === "not_observed") return;
    const canon = normalize(conceptId, raw);
    if (canon) set.add(canon);
}

function safeGet(obj, path, fallback = undefined) {
    let cur = obj;
    for (const p of path) {
        if (cur == null) return fallback;
        cur = cur[p];
    }
    return cur === undefined ? fallback : cur;
}

// ─── разбор одного файла ──────────────────────────────

function extractConcepts(doc) {
    const out = {};

    // верхнеуровневые
    out.silhouette_shape = new Set();
    addValue(out.silhouette_shape, "silhouette_shape",
        safeGet(doc, ["outfit_formula", "silhouette_shape"]));

    out.outfit_formula = new Set();
    addValue(out.outfit_formula, "outfit_formula",
        safeGet(doc, ["outfit_formula", "formula"]));

    out.style_category = new Set();
    addValue(out.style_category, "style_category",
        safeGet(doc, ["style_classification", "primary_category"]));

    out.style_tag = new Set();
    addValue(out.style_tag, "style_tag",
        safeGet(doc, ["style_classification", "secondary_tags"], []));

    out.season = new Set();
    addValue(out.season, "season", safeGet(doc, ["occasion_context", "season"]));

    out.formality = new Set();
    addValue(out.formality, "formality", doc.formality_level);

    out.principle = new Set();
    addValue(out.principle, "principle", safeGet(doc, ["principles_present"], []));

    out.exposed_zone = new Set();
    addValue(out.exposed_zone, "exposed_zone",
        safeGet(doc, ["gender_coding", "exposed_zones"], []));

    out.covered_zone = new Set();
    addValue(out.covered_zone, "covered_zone",
        safeGet(doc, ["gender_coding", "covered_zones"], []));

    out.silhouette_emphasis = new Set();
    addValue(out.silhouette_emphasis, "silhouette_emphasis",
        safeGet(doc, ["gender_coding", "silhouette_emphasis"], []));

    out.color_coding = new Set();
    addValue(out.color_coding, "color_coding",
        safeGet(doc, ["gender_coding", "color_coding"], []));

    out.material_coding = new Set();
    addValue(out.material_coding, "material_coding",
        safeGet(doc, ["gender_coding", "material_coding"], []));

    out.cut_coding = new Set();
    addValue(out.cut_coding, "cut_coding",
        safeGet(doc, ["gender_coding", "cut_coding"], []));

    out.detail_coding = new Set();
    addValue(out.detail_coding, "detail_coding",
        safeGet(doc, ["gender_coding", "detail_coding"], []));

    // по субъектам
    const subjects = safeGet(doc, ["subjects"], []);
    for (const sub of subjects) {
        if (sub.subject_type === "person" && sub.person) {
            const p = sub.person;

            out.body_position = out.body_position || new Set();
            addValue(out.body_position, "body_position",
                safeGet(p, ["pose", "body_position"]));

            out.body_orientation = out.body_orientation || new Set();
            addValue(out.body_orientation, "body_orientation",
                safeGet(p, ["pose", "orientation"]));

            out.body_stability = out.body_stability || new Set();
            addValue(out.body_stability, "body_stability",
                safeGet(p, ["pose_balance", "body_stability"]));

            out.pose_language = out.pose_language || new Set();
            addValue(out.pose_language, "pose_language",
                safeGet(p, ["pose_analysis", "pose_language"], []));

            const partsMap = safeGet(p, ["body_parts_map"], {});
            out.body_zone = out.body_zone || new Set();
            out.body_zone_visible = out.body_zone_visible || new Set();
            out.body_zone_hidden = out.body_zone_hidden || new Set();
            for (const [zone, info] of Object.entries(partsMap)) {
                addValue(out.body_zone, "body_zone", zone);
                if (info?.visibility === "visible")
                    addValue(out.body_zone_visible, "body_zone_visible", zone);
                if (info?.visibility === "hidden")
                    addValue(out.body_zone_hidden, "body_zone_hidden", zone);
            }
        }

        if (sub.subject_type === "garment" && sub.garment) {
            const g = sub.garment;

            out.material = out.material || new Set();
            addValue(out.material, "material",
                safeGet(g, ["appearance", "material", "value"]));

            out.texture_type = out.texture_type || new Set();
            addValue(out.texture_type, "texture_type",
                safeGet(g, ["appearance", "texture", "texture_type"]));

            out.color_temperature = out.color_temperature || new Set();
            addValue(out.color_temperature, "color_temperature",
                safeGet(g, ["color_analysis", "temperature"]));

            out.color_depth = out.color_depth || new Set();
            addValue(out.color_depth, "color_depth",
                safeGet(g, ["color_analysis", "depth"]));

            out.color_saturation = out.color_saturation || new Set();
            addValue(out.color_saturation, "color_saturation",
                safeGet(g, ["color_analysis", "saturation"]));

            out.color_contrast_role = out.color_contrast_role || new Set();
            addValue(out.color_contrast_role, "color_contrast_role",
                safeGet(g, ["color_analysis", "contrast_role"]));

            out.smoothness = out.smoothness || new Set();
            addValue(out.smoothness, "smoothness",
                safeGet(g, ["surface_analysis", "smoothness"]));

            out.sheen = out.sheen || new Set();
            addValue(out.sheen, "sheen",
                safeGet(g, ["surface_analysis", "sheen"]));

            out.transparency = out.transparency || new Set();
            addValue(out.transparency, "transparency",
                safeGet(g, ["surface_analysis", "transparency"]));

            out.line_direction = out.line_direction || new Set();
            addValue(out.line_direction, "line_direction",
                safeGet(g, ["line_analysis", "dominant_direction"]));

            out.line_source = out.line_source || new Set();
            addValue(out.line_source, "line_source",
                safeGet(g, ["line_analysis", "line_source"]));

            out.line_character = out.line_character || new Set();
            addValue(out.line_character, "line_character",
                safeGet(g, ["line_analysis", "line_character"], []));

            out.line_rhythm = out.line_rhythm || new Set();
            addValue(out.line_rhythm, "line_rhythm",
                safeGet(g, ["line_analysis", "line_rhythm"]));

            out.fit = out.fit || new Set();
            addValue(out.fit, "fit", g.fit);

            out.garment_category = out.garment_category || new Set();
            addValue(out.garment_category, "garment_category",
                safeGet(g, ["identification", "category"]));

            out.garment_type = out.garment_type || new Set();
            addValue(out.garment_type, "garment_type",
                safeGet(g, ["identification", "type"]));

            // construction
            const c = g.construction || {};

            const neckline = c.neckline;
            if (neckline?.status === "present" && neckline.value) {
                out.construction_neckline = out.construction_neckline || new Set();
                addValue(out.construction_neckline, "neckline", neckline.value);
            }
            const sleeves = c.sleeves;
            if (sleeves?.status === "present" && sleeves.value) {
                out.construction_sleeves = out.construction_sleeves || new Set();
                addValue(out.construction_sleeves, "sleeves", sleeves.value);
            }
            const waist = c.waist_design;
            if (waist?.status === "present" && waist.value) {
                out.construction_waist_design = out.construction_waist_design || new Set();
                addValue(out.construction_waist_design, "waist_design", waist.value);
            }
            const hem = c.hem;
            if (hem?.status === "present" && hem.value) {
                out.construction_hem = out.construction_hem || new Set();
                addValue(out.construction_hem, "hem", hem.value);
            }

            out.construction_detail = out.construction_detail || new Set();
            addValue(out.construction_detail, "construction_detail",
                safeGet(g, ["design_details"], []));
        }
    }

    return out;
}

// ─── проход по корпусу ────────────────────────────────

const files = fs.readdirSync(inputDir).filter((f) => f.endsWith(".json"));
console.log(`найдено файлов: ${files.length}`);

const photos = {};
const index = {};
const stats = {};
let processed = 0;
let failed = 0;

for (const file of files) {
    const full = path.join(inputDir, file);
    let doc;
    try {
        doc = JSON.parse(fs.readFileSync(full, "utf8"));
    } catch {
        failed++;
        continue;
    }

    const photoKey = doc.file_name || file;
    const concepts = extractConcepts(doc);

    const flat = {};
    for (const [k, set] of Object.entries(concepts)) {
        if (!set || set.size === 0) continue;
        flat[k] = [...set];
        index[k] = index[k] || {};
        for (const v of set) {
            index[k][v] = index[k][v] || [];
            index[k][v].push(photoKey);
            stats[k] = stats[k] || {};
            stats[k][v] = (stats[k][v] || 0) + 1;
        }
    }
    photos[photoKey] = flat;
    processed++;
}

const result = {
    version: "1.0",
    generated_at: new Date().toISOString(),
    source_dir: inputDir,
    total_photos: processed,
    failed_files: failed,
    concepts: index,
    photos,
    stats,
};

fs.mkdirSync(path.dirname(outFile), { recursive: true });
fs.writeFileSync(outFile, JSON.stringify(result, null, 2), "utf8");

console.log(`OK: ${processed} фото обработано, ${failed} пропущено`);
console.log(`индекс: ${outFile}`);
console.log("");
console.log("─ концепты и их значения ─");
for (const [k, m] of Object.entries(stats)) {
    const values = Object.entries(m).sort((a, b) => b[1] - a[1]);
    console.log(`${k.padEnd(26)} значений: ${values.length}`);
    for (const [v, c] of values.slice(0, 6)) {
        console.log(`  ${String(c).padStart(4)} × ${v}`);
    }
    if (values.length > 6) console.log(`  ... ещё ${values.length - 6}`);
}