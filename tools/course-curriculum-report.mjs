// tools/course-curriculum-report.mjs
//
// SISFLOW — EVGENIA COURSE CURRICULUM REPORT
//
// Показывает не качество JSON, а учебный потенциал 278 фотографий.
//
// Запуск:
//
// node .\tools\course-curriculum-report.mjs "C:\Go\sisflow-learning-module-v2\EXTRACTED\clothing-described\train-00000-of-00004\JSONS\Corrected"

import fs from "fs";
import path from "path";

const ROOT = process.argv[2];

if (!ROOT) {
  console.error("Usage: node course-curriculum-report.mjs <JSON_ROOT>");
  process.exit(1);
}

// ============================================================
// FILE LOADING
// ============================================================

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

function parseJson(text) {
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}

function extractRecords(value) {
  if (Array.isArray(value)) {
    return value.flatMap(extractRecords);
  }

  if (!value || typeof value !== "object") {
    return [];
  }

  for (const key of [
    "records",
    "items",
    "data",
    "photos",
    "images",
    "results",
    "examples",
    "entries"
  ]) {
    if (Array.isArray(value[key])) {
      return value[key].flatMap(extractRecords);
    }
  }

  return [value];
}

function loadRecords() {
  const records = [];

  for (const file of walk(ROOT)) {
    const text = fs.readFileSync(file, "utf8");
    const json = parseJson(text);

    if (json === null) continue;

    records.push(...extractRecords(json));
  }

  return records;
}

// ============================================================
// HELPERS
// ============================================================

function person(record) {
  return (record.subjects || []).find(
    s => s?.subject_type === "person"
  );
}

function garments(record) {
  return (record.subjects || []).filter(
    s =>
      s?.subject_type === "garment" ||
      s?.subject_type === "footwear" ||
      s?.subject_type === "accessory"
  );
}

function has(value) {
  return (
    value !== undefined &&
    value !== null &&
    value !== ""
  );
}

function add(set, value) {
  if (has(value)) set.add(String(value));
}

function addArray(set, values) {
  if (!Array.isArray(values)) return;

  for (const value of values) {
    add(set, value);
  }
}

// ============================================================
// CONCEPTS
// ============================================================

const concepts = {};

// Each concept:
//
// id
// module
// title
// description
// collect(record) -> Set of concepts present in photo
//

function concept(id, module, title, description, collect) {
  concepts[id] = {
    id,
    module,
    title,
    description,
    collect
  };
}

// ------------------------------------------------------------
// MODULE 1 — SEE THE BODY
// ------------------------------------------------------------

concept(
  "body_zones",
  "01 BODY",
  "Body zones",
  "Умение видеть отдельные зоны тела.",
  record => {
    const result = new Set();
    const p = person(record)?.person;

    if (!p?.body_parts_map) return result;

    for (const [zone, data] of Object.entries(
      p.body_parts_map
    )) {
      if (data?.visibility) {
        add(result, zone);
      }
    }

    return result;
  }
);

concept(
  "body_exposure",
  "01 BODY",
  "Exposed / covered body",
  "Умение замечать открытые и закрытые участки.",
  record => {
    const result = new Set();

    addArray(
      result,
      record.gender_coding?.exposed_zones
    );

    addArray(
      result,
      record.gender_coding?.covered_zones
    );

    return result;
  }
);

concept(
  "body_emphasis",
  "01 BODY",
  "Body emphasis",
  "Какие части тела визуально выделены.",
  record => {
    const result = new Set();

    addArray(
      result,
      record.gender_coding?.silhouette_emphasis
    );

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 2 — CLOTHING ↔ BODY
// ------------------------------------------------------------

concept(
  "defines_waist",
  "02 CLOTHING × BODY",
  "Defines waist",
  "Одежда визуально определяет линию талии.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      for (
        const e of
        g.garment?.garment_body_relationship
          ?.observed_effects || []
      ) {
        if (e?.type === "defines_waist") {
          result.add("defines_waist");
        }
      }
    }

    return result;
  }
);

concept(
  "emphasizes_line",
  "02 CLOTHING × BODY",
  "Emphasizes line",
  "Одежда создаёт или подчёркивает визуальную линию.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      for (
        const e of
        g.garment?.garment_body_relationship
          ?.observed_effects || []
      ) {
        if (e?.type === "emphasizes_line") {
          result.add("emphasizes_line");
        }
      }
    }

    return result;
  }
);

concept(
  "hides_contour",
  "02 CLOTHING × BODY",
  "Hides contour",
  "Одежда скрывает контур тела.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      for (
        const e of
        g.garment?.garment_body_relationship
          ?.observed_effects || []
      ) {
        if (e?.type === "hides_contour") {
          result.add("hides_contour");
        }
      }
    }

    return result;
  }
);

concept(
  "creates_volume",
  "02 CLOTHING × BODY",
  "Creates volume",
  "Одежда добавляет визуальный объём.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      for (
        const e of
        g.garment?.garment_body_relationship
          ?.observed_effects || []
      ) {
        if (e?.type === "creates_volume") {
          result.add("creates_volume");
        }
      }
    }

    return result;
  }
);

concept(
  "reveals_area",
  "02 CLOTHING × BODY",
  "Reveals area",
  "Одежда открывает участок тела.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      for (
        const e of
        g.garment?.garment_body_relationship
          ?.observed_effects || []
      ) {
        if (e?.type === "reveals_area") {
          result.add("reveals_area");
        }
      }
    }

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 3 — SILHOUETTE
// ------------------------------------------------------------

concept(
  "silhouette_shape",
  "03 SILHOUETTE",
  "Silhouette shape",
  "Умение распознавать общий силуэт образа.",
  record => {
    const result = new Set();

    add(
      result,
      record.outfit_formula?.silhouette_shape
    );

    return result;
  }
);

concept(
  "silhouette_emphasis",
  "03 SILHOUETTE",
  "Silhouette emphasis",
  "Какая зона или линия получает визуальный акцент.",
  record => {
    const result = new Set();

    addArray(
      result,
      record.gender_coding?.silhouette_emphasis
    );

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 4 — POSE
// ------------------------------------------------------------

concept(
  "pose_position",
  "04 POSE",
  "Body position",
  "Положение тела в пространстве.",
  record => {
    const result = new Set();
    const p = person(record)?.person;

    add(result, p?.pose?.body_position);
    add(result, p?.pose?.orientation);
    add(result, p?.pose?.torso_orientation);

    return result;
  }
);

concept(
  "pose_stability",
  "04 POSE",
  "Body stability",
  "Распределение веса и устойчивость.",
  record => {
    const result = new Set();
    const p = person(record)?.person;

    add(
      result,
      p?.pose_analysis?.body_stability
    );

    add(
      result,
      p?.pose_analysis?.weight_distribution
    );

    add(
      result,
      p?.pose_balance?.body_stability
    );

    return result;
  }
);

concept(
  "pose_language",
  "04 POSE",
  "Pose language",
  "Визуальные типы презентации тела.",
  record => {
    const result = new Set();
    const p = person(record)?.person;

    addArray(
      result,
      p?.pose_analysis?.pose_language
    );

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 5 — LINES
// ------------------------------------------------------------

concept(
  "line_direction",
  "05 LINES",
  "Line direction",
  "Направление визуальной линии.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.line_analysis?.dominant_direction
      );
    }

    return result;
  }
);

concept(
  "line_character",
  "05 LINES",
  "Line character",
  "Характер линии: мягкая, жёсткая, спокойная и т.д.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      addArray(
        result,
        g.garment?.line_analysis?.line_character
      );
    }

    return result;
  }
);

concept(
  "line_rhythm",
  "05 LINES",
  "Line rhythm",
  "Ритм повторения линий.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.line_analysis?.line_rhythm
      );
    }

    return result;
  }
);

concept(
  "line_source",
  "05 LINES",
  "Line source",
  "Откуда возникает линия: конструкция, контур, декор, принт.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.line_analysis?.line_source
      );
    }

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 6 — COLOR
// ------------------------------------------------------------

concept(
  "color_temperature",
  "06 COLOR",
  "Color temperature",
  "Тёплый, холодный или нейтральный цвет.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.color_analysis?.temperature
      );
    }

    return result;
  }
);

concept(
  "color_depth",
  "06 COLOR",
  "Color depth",
  "Светлота / глубина оттенка.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.color_analysis?.depth
      );
    }

    return result;
  }
);

concept(
  "color_saturation",
  "06 COLOR",
  "Color saturation",
  "Насыщенность цвета.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.color_analysis?.saturation
      );
    }

    return result;
  }
);

concept(
  "color_contrast",
  "06 COLOR",
  "Color contrast",
  "Роль цвета и контраст внутри образа.",
  record => {
    const result = new Set();

    addArray(
      result,
      record.gender_coding?.color_coding
    );

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.color_analysis?.contrast_role
      );
    }

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 7 — SURFACE
// ------------------------------------------------------------

concept(
  "surface_smoothness",
  "07 SURFACE",
  "Smoothness",
  "Гладкая, фактурная или шероховатая поверхность.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.surface_analysis?.smoothness
      );
    }

    return result;
  }
);

concept(
  "surface_sheen",
  "07 SURFACE",
  "Sheen",
  "Матовая, сатиновая, глянцевая или металлическая поверхность.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.surface_analysis?.sheen
      );
    }

    return result;
  }
);

concept(
  "surface_transparency",
  "07 SURFACE",
  "Transparency",
  "Непрозрачность / полупрозрачность.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.surface_analysis?.transparency
      );
    }

    return result;
  }
);

concept(
  "material",
  "07 SURFACE",
  "Material",
  "Визуально распознаваемый материал.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.appearance?.material?.value
      );
    }

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 8 — DETAILS
// ------------------------------------------------------------

concept(
  "construction_details",
  "08 DETAILS",
  "Construction details",
  "Конструктивные элементы одежды.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      addArray(
        result,
        g.garment?.design_details
      );
    }

    return result;
  }
);

concept(
  "neckline",
  "08 DETAILS",
  "Neckline",
  "Форма выреза.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.construction?.neckline?.value
      );
    }

    return result;
  }
);

concept(
  "sleeves",
  "08 DETAILS",
  "Sleeves",
  "Тип и наличие рукавов.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.construction?.sleeves?.value
      );
    }

    return result;
  }
);

concept(
  "waist_design",
  "08 DETAILS",
  "Waist construction",
  "Конструкция линии талии.",
  record => {
    const result = new Set();

    for (const g of garments(record)) {
      add(
        result,
        g.garment?.construction?.waist_design?.value
      );
    }

    return result;
  }
);

// ------------------------------------------------------------
// MODULE 9 — WHOLE IMAGE
// ------------------------------------------------------------

concept(
  "visual_principles",
  "09 WHOLE IMAGE",
  "Visual principles",
  "Принципы организации образа.",
  record => {
    const result = new Set();

    addArray(
      result,
      record.principles_present
    );

    return result;
  }
);

concept(
  "outfit_formula",
  "09 WHOLE IMAGE",
  "Outfit formula",
  "Как предметы собираются в единую конструкцию.",
  record => {
    const result = new Set();

    add(
      result,
      record.outfit_formula?.formula
    );

    return result;
  }
);

concept(
  "style_tags",
  "09 WHOLE IMAGE",
  "Style language",
  "Визуальные характеристики целого образа.",
  record => {
    const result = new Set();

    add(
      result,
      record.style_classification?.primary_category
    );

    addArray(
      result,
      record.style_classification?.secondary_tags
    );

    return result;
  }
);

// ============================================================
// ANALYZE CONCEPTS
// ============================================================

const records = loadRecords();

const photos = records.length;

const conceptResults = [];

for (const c of Object.values(concepts)) {
  const photoHits = new Set();
  const valueCounts = new Map();

  records.forEach((record, index) => {
    const values = c.collect(record);

    if (!values.size) return;

    photoHits.add(index);

    for (const value of values) {
      valueCounts.set(
        value,
        (valueCounts.get(value) || 0) + 1
      );
    }
  });

  const coverage =
    photos
      ? photoHits.size / photos * 100
      : 0;

  const values = [...valueCounts.entries()]
    .sort((a, b) => b[1] - a[1]);

  let level;

  if (
    coverage >= 70 &&
    values.length >= 4
  ) {
    level = "CORE";
  } else if (
    coverage >= 45 &&
    values.length >= 3
  ) {
    level = "USABLE";
  } else if (
    coverage >= 25 &&
    values.length >= 2
  ) {
    level = "PARTIAL";
  } else {
    level = "WEAK";
  }

  conceptResults.push({
    ...c,
    photos: photoHits.size,
    coverage,
    values,
    level
  });
}

// ============================================================
// HEADER
// ============================================================

console.log("");
console.log("============================================================");
console.log(" SISFLOW — EVGENIA COURSE CURRICULUM REPORT");
console.log("============================================================");
console.log("");

console.log(`PHOTO records : ${photos}`);

const uniquePhotos = new Set(
  records
    .map(r => r.file_name)
    .filter(Boolean)
);

console.log(`Unique photos : ${uniquePhotos.size}`);

console.log("");

console.log(
  "Единица анализа: фотография."
);

console.log(
  "Единица обучения: нормализованное визуальное понятие."
);

console.log("");

// ============================================================
// CONCEPT TABLE
// ============================================================

console.log("============================================================");
console.log(" CONCEPTS");
console.log("============================================================");
console.log("");

for (const module of [
  "01 BODY",
  "02 CLOTHING × BODY",
  "03 SILHOUETTE",
  "04 POSE",
  "05 LINES",
  "06 COLOR",
  "07 SURFACE",
  "08 DETAILS",
  "09 WHOLE IMAGE"
]) {
  console.log("");
  console.log(`### ${module}`);
  console.log("");

  for (
    const r of conceptResults.filter(
      x => x.module === module
    )
  ) {
    console.log(
      `${r.level.padEnd(8)} ` +
      `${r.title.padEnd(25)} ` +
      `${String(r.photos).padStart(4)}/${photos} ` +
      `${r.coverage.toFixed(1).padStart(5)}% ` +
      `values:${String(r.values.length).padStart(3)}`
    );
  }
}

// ============================================================
// TOP VALUES PER CONCEPT
// ============================================================

console.log("");
console.log("============================================================");
console.log(" TOP VALUES");
console.log("============================================================");
console.log("");

for (const r of conceptResults) {
  console.log(`--- ${r.title} ---`);

  if (!r.values.length) {
    console.log("  none");
  } else {
    for (const [value, count] of r.values.slice(0, 8)) {
      console.log(
        `  ${String(count).padStart(4)} × ${value}`
      );
    }
  }

  console.log("");
}

// ============================================================
// CONTRAST PAIRS
// ============================================================

const pairs = [
  [
    "defines_waist",
    "hides_contour",
    "waist definition ↔ contour hiding"
  ],
  [
    "reveals_area",
    "hides_contour",
    "reveals ↔ hides"
  ],
  [
    "creates_volume",
    "hides_contour",
    "volume ↔ contour"
  ],
  [
    "silhouette_shape",
    "silhouette_emphasis",
    "overall silhouette ↔ local emphasis"
  ],
  [
    "line_direction",
    "line_character",
    "direction ↔ character"
  ],
  [
    "line_rhythm",
    "line_source",
    "rhythm ↔ source"
  ],
  [
    "color_temperature",
    "color_depth",
    "temperature ↔ depth"
  ],
  [
    "color_depth",
    "color_saturation",
    "depth ↔ saturation"
  ],
  [
    "surface_smoothness",
    "surface_sheen",
    "texture ↔ sheen"
  ],
  [
    "surface_sheen",
    "surface_transparency",
    "sheen ↔ transparency"
  ],
  [
    "body_exposure",
    "silhouette_emphasis",
    "exposure ↔ emphasis"
  ],
  [
    "construction_details",
    "silhouette_shape",
    "detail ↔ whole silhouette"
  ]
];

console.log("============================================================");
console.log(" CONTRAST TRAINING");
console.log("============================================================");
console.log("");

for (const [a, b, title] of pairs) {
  const A = conceptResults.find(x => x.id === a);
  const B = conceptResults.find(x => x.id === b);

  if (!A || !B) continue;

  const usable =
    A.photos >= 20 &&
    B.photos >= 20;

  console.log(
    `${usable ? "READY " : "WEAK  "} ` +
    `${title}`
  );

  console.log(
    `       ${A.title}: ${A.photos}/${photos}`
  );

  console.log(
    `       ${B.title}: ${B.photos}/${photos}`
  );
}

console.log("");

// ============================================================
// COURSE MODULE SUMMARY
// ============================================================

console.log("============================================================");
console.log(" COURSE MODULE SUMMARY");
console.log("============================================================");
console.log("");

const modules = [
  "01 BODY",
  "02 CLOTHING × BODY",
  "03 SILHOUETTE",
  "04 POSE",
  "05 LINES",
  "06 COLOR",
  "07 SURFACE",
  "08 DETAILS",
  "09 WHOLE IMAGE"
];

for (const module of modules) {
  const items = conceptResults.filter(
    x => x.module === module
  );

  const core = items.filter(
    x => x.level === "CORE"
  ).length;

  const usable = items.filter(
    x => x.level === "USABLE"
  ).length;

  const partial = items.filter(
    x => x.level === "PARTIAL"
  ).length;

  console.log(
    `${module.padEnd(22)} ` +
    `CORE:${core} ` +
    `USABLE:${usable} ` +
    `PARTIAL:${partial}`
  );
}

console.log("");

// ============================================================
// LEARNING ENGINE
// ============================================================

console.log("============================================================");
console.log(" LEARNING ENGINE READINESS");
console.log("============================================================");
console.log("");

for (const r of conceptResults) {
  let operations = [];

  if (r.level === "CORE") {
    operations = [
      "recognition",
      "discrimination",
      "feature_identification",
      "guided_practice",
      "independent_series"
    ];
  } else if (r.level === "USABLE") {
    operations = [
      "recognition",
      "discrimination",
      "feature_identification"
    ];
  } else if (r.level === "PARTIAL") {
    operations = [
      "recognition",
      "basic discrimination"
    ];
  } else {
    operations = [
      "insufficient for standalone module"
    ];
  }

  console.log(
    `${r.title.padEnd(28)} → ` +
    operations.join(" → ")
  );
}

console.log("");

// ============================================================
// FINAL
// ============================================================

const core = conceptResults.filter(
  x => x.level === "CORE"
);

const usable = conceptResults.filter(
  x => x.level === "USABLE"
);

const partial = conceptResults.filter(
  x => x.level === "PARTIAL"
);

const weak = conceptResults.filter(
  x => x.level === "WEAK"
);

console.log("============================================================");
console.log(" CURRICULUM READINESS");
console.log("============================================================");
console.log("");

console.log(`CORE concepts    : ${core.length}`);
console.log(`USABLE concepts  : ${usable.length}`);
console.log(`PARTIAL concepts : ${partial.length}`);
console.log(`WEAK concepts    : ${weak.length}`);

console.log("");

console.log(
  "CORE:",
  core.map(x => x.title).join(", ")
);

console.log("");

console.log(
  "USABLE:",
  usable.map(x => x.title).join(", ")
);

console.log("");

console.log(
  "PARTIAL:",
  partial.map(x => x.title).join(", ")
);

console.log("");

console.log(
  "WEAK:",
  weak.map(x => x.title).join(", ")
);

console.log("");

console.log("============================================================");
console.log(" END");
console.log("============================================================");