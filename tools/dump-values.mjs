#!/usr/bin/env node
// Usage:
//   node tools/dump-values.mjs <dir> [--concept <id>] [--min N]

import fs from "node:fs";
import path from "node:path";
import { normalize } from "./normalize.mjs";

const args = process.argv.slice(2);
if (args.length === 0) {
    console.error("usage: node tools/dump-values.mjs <dir> [--concept <id>] [--min N]");
    process.exit(2);
}

let inputDir = null;
let onlyConcept = null;
let minCount = 2;
for (let i = 0; i < args.length; i++) {
    if (args[i] === "--concept") onlyConcept = args[++i];
    else if (args[i] === "--min") minCount = parseInt(args[++i], 10);
    else if (!inputDir) inputDir = args[i];
}

// ─── те же концепты, что в build-concept-index ────────

function person(record) {
    return (record.subjects || []).find((s) => s?.subject_type === "person");
}
function garments(record) {
    return (record.subjects || []).filter(
        (s) =>
            s?.subject_type === "garment" ||
            s?.subject_type === "footwear" ||
            s?.subject_type === "accessory"
    );
}
function has(v) { return v !== undefined && v !== null && v !== ""; }

function collect(record) {
    const sets = {};
    const push = (k, val) => {
        if (!has(val)) return;
        if (Array.isArray(val)) {
            for (const v of val) push(k, v);
            return;
        }
        sets[k] = sets[k] || new Set();
        sets[k].add(String(val));
    };

    push("silhouette_shape", record.outfit_formula?.silhouette_shape);
    push("outfit_formula", record.outfit_formula?.formula);
    push("style_category", record.style_classification?.primary_category);
    push("style_tag", record.style_classification?.secondary_tags);
    push("principle", record.principles_present);
    push("exposed_zone", record.gender_coding?.exposed_zones);
    push("covered_zone", record.gender_coding?.covered_zones);
    push("silhouette_emphasis", record.gender_coding?.silhouette_emphasis);
    push("color_coding", record.gender_coding?.color_coding);
    push("material_coding", record.gender_coding?.material_coding);
    push("cut_coding", record.gender_coding?.cut_coding);
    push("detail_coding", record.gender_coding?.detail_coding);

    const p = person(record)?.person;
    if (p) {
        push("body_position", p.pose?.body_position);
        push("body_orientation", p.pose?.orientation);
        push("body_stability", p.pose_balance?.body_stability);
        push("pose_language", p.pose_analysis?.pose_language);
        if (p.body_parts_map) {
            for (const [zone, info] of Object.entries(p.body_parts_map)) {
                push("body_zone", zone);
                if (info?.visibility === "visible") push("body_zone_visible", zone);
                if (info?.visibility === "hidden") push("body_zone_hidden", zone);
            }
        }
    }

    for (const g of garments(record)) {
        const ga = g.garment;
        if (!ga) continue;
        push("material", ga.appearance?.material?.value);
        push("texture_type", ga.appearance?.texture?.texture_type);
        push("color_temperature", ga.color_analysis?.temperature);
        push("color_depth", ga.color_analysis?.depth);
        push("color_saturation", ga.color_analysis?.saturation);
        push("color_contrast_role", ga.color_analysis?.contrast_role);
        push("smoothness", ga.surface_analysis?.smoothness);
        push("sheen", ga.surface_analysis?.sheen);
        push("transparency", ga.surface_analysis?.transparency);
        push("line_direction", ga.line_analysis?.dominant_direction);
        push("line_source", ga.line_analysis?.line_source);
        push("line_character", ga.line_analysis?.line_character);
        push("line_rhythm", ga.line_analysis?.line_rhythm);
        push("fit", ga.fit);
        push("garment_category", ga.identification?.category);
        push("garment_type", ga.identification?.type);
        const c = ga.construction || {};
        if (c.neckline?.status === "present" && c.neckline.value) push("neckline", c.neckline.value);
        if (c.sleeves?.status === "present" && c.sleeves.value) push("sleeves", c.sleeves.value);
        if (c.waist_design?.status === "present" && c.waist_design.value) push("waist_design", c.waist_design.value);
        if (c.hem?.status === "present" && c.hem.value) push("hem", c.hem.value);
        push("construction_detail", ga.design_details);
    }

    return sets;
}

// ─── проход ────────────────────────────────────────────

const files = fs.readdirSync(inputDir).filter((f) => f.endsWith(".json"));
const counters = {};

for (const f of files) {
    let doc;
    try {
        doc = JSON.parse(fs.readFileSync(path.join(inputDir, f), "utf8"));
    } catch { continue; }
    const sets = collect(doc);
    for (const [cid, set] of Object.entries(sets)) {
        counters[cid] = counters[cid] || new Map();
        for (const v of set) {
            const canon = normalize(cid, v);
            if (!canon) continue;
            counters[cid].set(canon, (counters[cid].get(canon) || 0) + 1);
        }
    }
}

const target = onlyConcept ? [onlyConcept] : Object.keys(counters);
for (const cid of target) {
    const m = counters[cid];
    if (!m) {
        console.log(`\n### ${cid} — нет данных`);
        continue;
    }
    const values = [...m.entries()].sort((a, b) => b[1] - a[1]);
    const total = values.reduce((s, [, c]) => s + c, 0);
    const filtered = values.filter(([, c]) => c >= minCount);

    console.log(`\n### ${cid} — ${values.length} значений, показов ${total}`);
    for (const [v, c] of filtered) {
        console.log(`    ${String(c).padStart(4)} × ${v}`);
    }
}