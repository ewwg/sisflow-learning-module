// tools/course-report.mjs
//
// COURSE READINESS REPORT
// Оценивает не качество JSON, а пригодность датасета
// для обучения визуальному восприятию.
//
// Запуск:
// node .\tools\course-report.mjs "C:\Go\sisflow-learning-module-v2\EXTRACTED\clothing-described\train-00000-of-00004\JSONS\Corrected"

import fs from "fs";
import path from "path";

const ROOT = process.argv[2];

if (!ROOT) {
  console.error("Usage: node course-report.mjs <JSON_ROOT>");
  process.exit(1);
}

// ------------------------------------------------------------
// FILES
// ------------------------------------------------------------

function walk(dir) {
  const result = [];

  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);

    if (entry.isDirectory()) {
      result.push(...walk(full));
    } else if (
      entry.isFile() &&
      entry.name.toLowerCase().endsWith(".json") &&
      !entry.name.startsWith("_")
    ) {
      result.push(full);
    }
  }

  return result;
}

// ------------------------------------------------------------
// JSON PARSER
// ------------------------------------------------------------

function parseJsonValues(text) {
  try {
    const parsed = JSON.parse(text);

    return [
      {
        value: parsed,
        mode: Array.isArray(parsed) ? "array" : "object"
      }
    ];
  } catch {
    // fallback for JSONL / concatenated JSON
  }

  const values = [];
  let i = 0;

  while (i < text.length) {
    while (i < text.length && /\s/.test(text[i])) i++;

    if (i >= text.length) break;

    const start = i;
    const first = text[i];

    if (first !== "{" && first !== "[") {
      const nl = text.indexOf("\n", i);
      const end = nl === -1 ? text.length : nl;

      const line = text.slice(i, end).trim();

      if (line) {
        try {
          const parsed = JSON.parse(line);

          values.push({
            value: parsed,
            mode: Array.isArray(parsed)
              ? "jsonl-array"
              : "jsonl-object"
          });

          i = end + 1;
          continue;
        } catch {}
      }

      i++;
      continue;
    }

    let depth = 0;
    let inString = false;
    let escaped = false;

    for (; i < text.length; i++) {
      const ch = text[i];

      if (inString) {
        if (escaped) {
          escaped = false;
        } else if (ch === "\\") {
          escaped = true;
        } else if (ch === '"') {
          inString = false;
        }
        continue;
      }

      if (ch === '"') {
        inString = true;
        continue;
      }

      if (ch === "{" || ch === "[") {
        depth++;
      }

      if (ch === "}" || ch === "]") {
        depth--;

        if (depth === 0) {
          const raw = text.slice(start, i + 1);

          try {
            const parsed = JSON.parse(raw);

            values.push({
              value: parsed,
              mode: Array.isArray(parsed)
                ? "stream-array"
                : "stream-object"
            });
          } catch {}

          i++;
          break;
        }
      }
    }
  }

  return values;
}

function extractRecords(value) {
  if (Array.isArray(value)) {
    return value.flatMap(extractRecords);
  }

  if (!value || typeof value !== "object") {
    return [];
  }

  const wrapperKeys = [
    "records",
    "items",
    "data",
    "photos",
    "images",
    "results",
    "examples",
    "entries"
  ];

  for (const key of wrapperKeys) {
    if (Array.isArray(value[key])) {
      return value[key].flatMap(extractRecords);
    }
  }

  return [value];
}

// ------------------------------------------------------------
// HELPERS
// ------------------------------------------------------------

function flattenStrings(value, result = []) {
  if (typeof value === "string") {
    result.push(value);
    return result;
  }

  if (Array.isArray(value)) {
    for (const item of value) {
      flattenStrings(item, result);
    }
    return result;
  }

  if (value && typeof value === "object") {
    for (const item of Object.values(value)) {
      flattenStrings(item, result);
    }
  }

  return result;
}

function uniqueCount(values) {
  return new Set(
    values
      .filter(v => v !== undefined && v !== null && v !== "")
      .map(v => typeof v === "string" ? v : JSON.stringify(v))
  ).size;
}

function countNonEmpty(values) {
  return values.filter(
    v => v !== undefined &&
         v !== null &&
         v !== "" &&
         !(Array.isArray(v) && v.length === 0)
  ).length;
}

function getSubject(record, type) {
  return (record.subjects || []).find(
    s => s?.subject_type === type
  );
}

function getGarments(record) {
  return (record.subjects || []).filter(
    s =>
      s?.subject_type === "garment" ||
      s?.subject_type === "footwear" ||
      s?.subject_type === "accessory"
  );
}

function getPerson(record) {
  return getSubject(record, "person");
}

// ------------------------------------------------------------
// ENTROPY
// ------------------------------------------------------------

function entropy(values) {
  const clean = values.filter(
    v => v !== undefined &&
         v !== null &&
         v !== ""
  );

  if (!clean.length) return 0;

  const counts = new Map();

  for (const value of clean) {
    const key =
      typeof value === "string"
        ? value
        : JSON.stringify(value);

    counts.set(key, (counts.get(key) || 0) + 1);
  }

  let h = 0;

  for (const count of counts.values()) {
    const p = count / clean.length;
    h -= p * Math.log2(p);
  }

  const max = Math.log2(counts.size || 1);

  return max ? h / max : 0;
}

// ------------------------------------------------------------
// COURSE SKILLS
// ------------------------------------------------------------

const skills = {
  body_zones: {
    title: "BODY ZONES",
    description:
      "Умение видеть отдельные части тела и их визуальную доступность.",
    collect(records) {
      const values = [];

      for (const record of records) {
        const person = getPerson(record);
        const map = person?.person?.body_parts_map;

        if (!map) continue;

        for (const [zone, data] of Object.entries(map)) {
          if (data?.visibility) {
            values.push(`${zone}:${data.visibility}`);
          }

          for (const detail of data?.details || []) {
            if (detail) values.push(detail);
          }
        }
      }

      return values;
    }
  },

  exposure: {
    title: "OPEN / COVERED BODY",
    description:
      "Умение замечать открытые и закрытые участки тела.",
    collect(records) {
      const values = [];

      for (const record of records) {
        const coding = record.gender_coding;

        for (const zone of coding?.exposed_zones || []) {
          values.push(`exposed:${zone}`);
        }

        for (const zone of coding?.covered_zones || []) {
          values.push(`covered:${zone}`);
        }
      }

      return values;
    }
  },

  clothing_body: {
    title: "CLOTHING ↔ BODY",
    description:
      "Умение видеть, что одежда делает с телом визуально.",
    collect(records) {
      const values = [];

      for (const record of records) {
        for (const subject of getGarments(record)) {
          for (
            const effect of
            subject.garment?.garment_body_relationship?.observed_effects || []
          ) {
            if (effect?.type) {
              values.push(effect.type);
            }
          }
        }

        for (const effect of record.derived_visual_effects || []) {
          if (effect?.effect) {
            values.push(effect.effect);
          }
        }
      }

      return values;
    }
  },

  silhouette: {
    title: "SILHOUETTE",
    description:
      "Умение видеть общий контур, пропорции и силуэт.",
    collect(records) {
      const values = [];

      for (const record of records) {
        if (record.outfit_formula?.silhouette_shape) {
          values.push(record.outfit_formula.silhouette_shape);
        }

        for (const value of record.gender_coding?.silhouette_emphasis || []) {
          values.push(value);
        }

        const person = getPerson(record);

        for (
          const value of
          person?.person?.silhouette_analysis
            ?.combined_silhouette?.features || []
        ) {
          values.push(value);
        }
      }

      return values;
    }
  },

  pose: {
    title: "POSE",
    description:
      "Умение видеть положение тела, опору, устойчивость и презентацию.",
    collect(records) {
      const values = [];

      for (const record of records) {
        const person = getPerson(record);
        const p = person?.person;

        if (!p) continue;

        for (const key of [
          "body_position",
          "orientation",
          "torso_orientation",
          "weight_distribution"
        ]) {
          if (p.pose?.[key]) {
            values.push(p.pose[key]);
          }
        }

        for (const value of p.pose?.arms_position || []) {
          values.push(value);
        }

        for (const value of p.pose?.hands_position || []) {
          values.push(value);
        }

        for (const value of p.pose?.leg_position || []) {
          values.push(value);
        }

        if (p.pose_analysis?.base_pose) {
          values.push(p.pose_analysis.base_pose);
        }

        for (const value of p.pose_analysis?.pose_language || []) {
          values.push(value);
        }

        for (const value of record.gender_coding?.presentation_coding || []) {
          values.push(value);
        }
      }

      return values;
    }
  },

  lines: {
    title: "LINES",
    description:
      "Умение замечать направление, характер, ритм и источник линий.",
    collect(records) {
      const values = [];

      for (const record of records) {
        for (const subject of getGarments(record)) {
          const line = subject.garment?.line_analysis;

          if (!line) continue;

          for (const key of [
            "dominant_direction",
            "line_weight",
            "line_character",
            "line_curvature",
            "line_rhythm",
            "line_length",
            "line_source"
          ]) {
            if (line[key]) {
              if (Array.isArray(line[key])) {
                values.push(...line[key]);
              } else {
                values.push(line[key]);
              }
            }
          }

          values.push(...(line.line_types || []));
        }
      }

      return values;
    }
  },

  color: {
    title: "COLOR",
    description:
      "Умение видеть цвет, температуру, глубину, насыщенность и контраст.",
    collect(records) {
      const values = [];

      for (const record of records) {
        const c = record.photo_aspects?.colors;

        for (const value of c?.primary_colors || []) {
          values.push(value);
        }

        for (const value of c?.palette || []) {
          values.push(value);
        }

        const coding = record.gender_coding?.color_coding || [];
        values.push(...coding);

        for (const subject of getGarments(record)) {
          const a = subject.garment?.color_analysis;

          if (!a) continue;

          for (const key of [
            "temperature",
            "depth",
            "saturation",
            "brightness",
            "contrast_role"
          ]) {
            if (a[key]) values.push(a[key]);
          }
        }
      }

      return values;
    }
  },

  surface: {
    title: "SURFACE / TEXTURE",
    description:
      "Умение видеть гладкость, фактуру, блеск, прозрачность и поверхность.",
    collect(records) {
      const values = [];

      for (const subject of records.flatMap(getGarments)) {
        const garment = subject.garment;

        const surface = garment?.surface_analysis;

        if (surface) {
          for (const key of [
            "smoothness",
            "sheen",
            "transparency",
            "pile",
            "reflectivity"
          ]) {
            if (surface[key]) values.push(surface[key]);
          }
        }

        if (garment?.appearance?.texture?.texture_type) {
          values.push(
            garment.appearance.texture.texture_type
          );
        }

        if (garment?.appearance?.material?.value) {
          values.push(
            garment.appearance.material.value
          );
        }

        for (
          const value of
          garment?.appearance?.material?.observed_properties || []
        ) {
          values.push(value);
        }
      }

      return values;
    }
  },

  details: {
    title: "CLOTHING DETAILS",
    description:
      "Умение замечать маленькие конструктивные и декоративные детали.",
    collect(records) {
      const values = [];

      for (const subject of records.flatMap(getGarments)) {
        values.push(
          ...(subject.garment?.design_details || [])
        );

        const construction =
          subject.garment?.construction;

        if (construction) {
          for (const [key, value] of Object.entries(construction)) {
            if (
              value &&
              typeof value === "object" &&
              value.value
            ) {
              values.push(`${key}:${value.value}`);
            }
          }
        }
      }

      return values;
    }
  },

  whole_image: {
    title: "WHOLE IMAGE",
    description:
      "Умение собрать одежду, тело, силуэт, цвет и детали в единый образ.",
    collect(records) {
      const values = [];

      for (const record of records) {
        for (const value of record.principles_present || []) {
          values.push(value);
        }

        if (record.outfit_formula?.formula) {
          values.push(record.outfit_formula.formula);
        }

        if (record.outfit_formula?.silhouette_shape) {
          values.push(record.outfit_formula.silhouette_shape);
        }

        for (
          const value of
          record.style_classification?.secondary_tags || []
        ) {
          values.push(value);
        }

        for (
          const value of
          record.outfit_visual_analysis?.key_fashion_terms || []
        ) {
          values.push(value);
        }
      }

      return values;
    }
  }
};

// ------------------------------------------------------------
// LOAD DATA
// ------------------------------------------------------------

const files = walk(ROOT);
const records = [];

let broken = 0;
let empty = 0;

for (const file of files) {
  let text;

  try {
    text = fs.readFileSync(file, "utf8");
  } catch {
    broken++;
    continue;
  }

  if (!text.trim()) {
    empty++;
    continue;
  }

  const values = parseJsonValues(text);

  for (const value of values) {
    records.push(...extractRecords(value.value));
  }
}

// ------------------------------------------------------------
// PHOTO IDENTITY
// ------------------------------------------------------------

const photoNames = new Set();

for (const record of records) {
  if (record.file_name) {
    photoNames.add(record.file_name);
  }
}

// ------------------------------------------------------------
// REPORT HEADER
// ------------------------------------------------------------

console.log("");
console.log("============================================================");
console.log(" SISFLOW — EVGENIA COURSE READINESS REPORT");
console.log("============================================================");
console.log("");

console.log(`JSON files       : ${files.length}`);
console.log(`PHOTO records    : ${records.length}`);
console.log(`Unique photos    : ${photoNames.size}`);
console.log(`Broken files     : ${broken}`);
console.log(`Empty files      : ${empty}`);

console.log("");

if (records.length !== 278 || photoNames.size !== 278) {
  console.log("WARNING: dataset identity mismatch.");
  console.log("");
} else {
  console.log("DATASET CHECK: OK — 278 unique photographs.");
  console.log("");
}

// ------------------------------------------------------------
// COURSE SKILL REPORT
// ------------------------------------------------------------

console.log("============================================================");
console.log(" COURSE SKILLS");
console.log("============================================================");
console.log("");

const results = [];

for (const [id, skill] of Object.entries(skills)) {
  const values = skill.collect(records);

  const filled = countNonEmpty(values);
  const unique = uniqueCount(values);
  const h = entropy(values);

  const coverage = Math.min(
    100,
    (filled / records.length) * 100
  );

  let readiness;

  if (coverage >= 70 && unique >= 10) {
    readiness = "STRONG";
  } else if (coverage >= 45 && unique >= 6) {
    readiness = "USABLE";
  } else if (coverage >= 25 && unique >= 3) {
    readiness = "PARTIAL";
  } else {
    readiness = "WEAK";
  }

  results.push({
    id,
    title: skill.title,
    coverage,
    unique,
    entropy: h,
    readiness,
    values
  });
}

for (const r of results) {
  console.log(
    `${r.title.padEnd(25)} ` +
    `${r.readiness.padEnd(8)} ` +
    `coverage ${r.coverage.toFixed(1).padStart(5)}% ` +
    `unique ${String(r.unique).padStart(5)} ` +
    `entropy ${r.entropy.toFixed(3)}`
  );
}

console.log("");

// ------------------------------------------------------------
// TOP MANIFESTATIONS
// ------------------------------------------------------------

console.log("============================================================");
console.log(" TOP TEACHABLE MANIFESTATIONS");
console.log("============================================================");
console.log("");

for (const r of results) {
  const counts = new Map();

  for (const value of r.values) {
    if (
      value === undefined ||
      value === null ||
      value === ""
    ) continue;

    const key =
      typeof value === "string"
        ? value
        : JSON.stringify(value);

    counts.set(key, (counts.get(key) || 0) + 1);
  }

  const top = [...counts.entries()]
    .sort((a, b) => b[1] - a[1])
    .slice(0, 10);

  console.log(`--- ${r.title} ---`);

  if (!top.length) {
    console.log("  no usable manifestations");
  } else {
    for (const [value, count] of top) {
      console.log(
        `  ${String(count).padStart(4)} × ${value}`
      );
    }
  }

  console.log("");
}

// ------------------------------------------------------------
// BODY ZONE COVERAGE
// ------------------------------------------------------------

console.log("============================================================");
console.log(" BODY ZONE COVERAGE");
console.log("============================================================");
console.log("");

const bodyZones = [
  "head",
  "face",
  "hair",
  "neck",
  "shoulders",
  "arms",
  "hands",
  "torso",
  "chest",
  "waist",
  "abdomen",
  "hips",
  "legs",
  "feet"
];

for (const zone of bodyZones) {
  let count = 0;

  for (const record of records) {
    const person = getPerson(record);
    const data =
      person?.person?.body_parts_map?.[zone];

    if (
      data &&
      data.visibility &&
      data.visibility !== "unknown"
    ) {
      count++;
    }
  }

  const percent =
    records.length
      ? count / records.length * 100
      : 0;

  console.log(
    `${zone.padEnd(12)} ${String(count).padStart(4)}/` +
    `${records.length}  ${percent.toFixed(1)}%`
  );
}

console.log("");

// ------------------------------------------------------------
// DETAILS
// ------------------------------------------------------------

console.log("============================================================");
console.log(" CLOTHING DETAILS");
console.log("============================================================");
console.log("");

const detailCounts = new Map();
let photosWithDetails = 0;

for (const record of records) {
  const details = [];

  for (const subject of getGarments(record)) {
    details.push(
      ...(subject.garment?.design_details || [])
    );
  }

  if (details.length) {
    photosWithDetails++;
  }

  for (const detail of details) {
    detailCounts.set(
      detail,
      (detailCounts.get(detail) || 0) + 1
    );
  }
}

console.log(
  `Photos with details : ${photosWithDetails}/${records.length} ` +
  `(${(photosWithDetails / records.length * 100).toFixed(1)}%)`
);

console.log(
  `Unique details      : ${detailCounts.size}`
);

console.log("");

for (
  const [detail, count] of
  [...detailCounts.entries()]
    .sort((a, b) => b[1] - a[1])
    .slice(0, 40)
) {
  console.log(
    `${String(count).padStart(4)} × ${detail}`
  );
}

console.log("");

// ------------------------------------------------------------
// LEARNING ENGINE OPERATIONS
// ------------------------------------------------------------

console.log("============================================================");
console.log(" LEARNING ENGINE");
console.log("============================================================");
console.log("");

const operationMap = {
  body_zones: [
    "recognition",
    "discrimination",
    "feature_identification"
  ],

  exposure: [
    "recognition",
    "discrimination",
    "feature_identification"
  ],

  clothing_body: [
    "recognition",
    "discrimination",
    "application"
  ],

  silhouette: [
    "recognition",
    "discrimination",
    "feature_identification",
    "application"
  ],

  pose: [
    "recognition",
    "discrimination",
    "feature_identification"
  ],

  lines: [
    "recognition",
    "discrimination",
    "feature_identification",
    "application"
  ],

  color: [
    "recognition",
    "discrimination",
    "feature_identification",
    "application"
  ],

  surface: [
    "recognition",
    "discrimination",
    "feature_identification"
  ],

  details: [
    "recognition",
    "discrimination",
    "feature_identification"
  ],

  whole_image: [
    "recognition",
    "discrimination",
    "application",
    "explanation",
    "transfer"
  ]
};

for (const r of results) {
  const operations = operationMap[r.id] || [];

  console.log(
    `${r.title.padEnd(25)} → ` +
    operations.join(" → ")
  );
}

console.log("");

// ------------------------------------------------------------
// FINAL COURSE MAP
// ------------------------------------------------------------

console.log("============================================================");
console.log(" COURSE MAP");
console.log("============================================================");
console.log("");

const strong = results.filter(
  r => r.readiness === "STRONG"
);

const usable = results.filter(
  r => r.readiness === "USABLE"
);

const partial = results.filter(
  r => r.readiness === "PARTIAL"
);

const weak = results.filter(
  r => r.readiness === "WEAK"
);

console.log(
  `STRONG  : ${strong.length} — ` +
  strong.map(x => x.title).join(", ")
);

console.log(
  `USABLE  : ${usable.length} — ` +
  usable.map(x => x.title).join(", ")
);

console.log(
  `PARTIAL : ${partial.length} — ` +
  partial.map(x => x.title).join(", ")
);

console.log(
  `WEAK    : ${weak.length} — ` +
  weak.map(x => x.title).join(", ")
);

console.log("");

console.log("============================================================");
console.log(" INTERPRETATION");
console.log("============================================================");
console.log("");

console.log(
  "Этот отчёт оценивает наличие материала для формирования");
console.log(
  "визуальных навыков, а не полноту JSON-схемы."
);

console.log("");

console.log(
  "Основная единица обучения: фотография."
);

console.log("");

console.log(
  "Цель: определить, какие визуальные операции уже можно");
console.log(
  "строить в Learning Engine на имеющихся 278 фотографиях."
);

console.log("");