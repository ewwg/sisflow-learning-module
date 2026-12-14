/**
 * Загрузка JSON-файлов в БД.
 *
 * Использование:
 *   node tools/load-db.mjs <dir> <source> <path-prefix>
 *
 * Пример:
 *   node tools/load-db.mjs "C:/Go/.../Correcred" clothing "content/images/figaro/"
 */

import { readFileSync, readdirSync, statSync } from "fs";
import { join } from "path";
import pg from "pg";

// ==== АРГУМЕНТЫ ====
const [, , dirArg, sourceArg, pathPrefixArg] = process.argv;

if (!dirArg || !sourceArg || !pathPrefixArg) {
  console.error("Usage:");
  console.error("  node tools/load-db.mjs <dir> <source> <path-prefix>");
  console.error();
  console.error("Пример:");
  console.error('  node tools/load-db.mjs "C:/Go/.../Correcred" clothing "content/images/figaro/"');
  process.exit(1);
}

const DIR = dirArg;
const SOURCE = sourceArg;
const PATH_PREFIX = pathPrefixArg;

// ==== БД ====
const DB = {
  host: process.env.PGHOST || "localhost",
  port: Number(process.env.PGPORT) || 5432,
  database: process.env.PGDATABASE || "sisflow",
  user: process.env.PGUSER || "postgres",
  password: process.env.PGPASSWORD || "postgres",
};

// ==== ПРОВЕРКА ПАПКИ ====
try {
  const st = statSync(DIR);
  if (!st.isDirectory()) {
    console.error(`Не папка: ${DIR}`);
    process.exit(1);
  }
} catch {
  console.error(`Папка не найдена: ${DIR}`);
  process.exit(1);
}

// ==== СХЕМА ====
const SCHEMA_SQL = `
CREATE TABLE IF NOT EXISTS photos (
  id              BIGSERIAL PRIMARY KEY,
  code            TEXT NOT NULL UNIQUE,
  path            TEXT NOT NULL,
  source          TEXT,
  analysis        JSONB NOT NULL,
  schema_version  INTEGER NOT NULL,
  is_multi_person BOOLEAN NOT NULL DEFAULT FALSE,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_photos_source ON photos(source);
CREATE INDEX IF NOT EXISTS idx_photos_analysis ON photos USING GIN (analysis jsonb_path_ops);
`;

// ==== MAIN ====
console.log(`Папка:       ${DIR}`);
console.log(`Source:      ${SOURCE}`);
console.log(`Path prefix: ${PATH_PREFIX}`);
console.log();

const client = new pg.Client(DB);
await client.connect();
await client.query(SCHEMA_SQL);

const files = readdirSync(DIR).filter(f => f.endsWith(".json"));
console.log(`Файлов: ${files.length}`);

let total = 0, ok = 0, skip = 0, fail = 0;

for (const f of files) {
  const raw = readFileSync(join(DIR, f), "utf-8");
  let doc;
  try { doc = JSON.parse(raw); }
  catch (e) { console.log(`✗ ${f}: ${e.message}`); fail++; continue; }

  const photos = Array.isArray(doc) ? doc : (Array.isArray(doc.photos) ? doc.photos : [doc]);
  total += photos.length;

  for (const p of photos) {
    const name = p.file_name;
    if (!name) { skip++; continue; }
    const code = name.replace(/\.jpg$/i, "");
    const path = PATH_PREFIX + name;

    try {
      const r = await client.query(`
        INSERT INTO photos (code, path, source, analysis, schema_version, is_multi_person)
        VALUES ($1, $2, $3, $4, $5, $6)
        ON CONFLICT (code) DO UPDATE SET
          analysis = EXCLUDED.analysis,
          is_multi_person = EXCLUDED.is_multi_person
        RETURNING id
      `, [
        code,
        path,
        SOURCE,
        p,
        p.schema_version || 5,
        p.is_multi_person || false,
      ]);
      ok++;
      console.log(`  ✓ ${code} → id=${r.rows[0].id}`);
    } catch (e) {
      console.log(`  ✗ ${code}: ${e.message}`);
      fail++;
    }
  }
}

console.log(`\nВсего фото в файлах: ${total}`);
console.log(`Вставлено/обновлено: ${ok}`);
console.log(`Пропущено:           ${skip}`);
console.log(`Ошибок:              ${fail}`);

await client.end();