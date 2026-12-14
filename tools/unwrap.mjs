import { readFileSync, writeFileSync, readdirSync } from "fs";
import { join } from "path";

const dir = "C:/Go/sisflow-learning-module-v2/EXTRACTED/clothing-described/train-00000-of-00004/JSONS";
const outDir = "C:/Go/sisflow-learning-module-v2/EXTRACTED/clothing-described/train-00000-of-00004/CLEAN";

import { mkdirSync, existsSync } from "fs";
if (!existsSync(outDir)) mkdirSync(outDir, { recursive: true });

const files = readdirSync(dir).filter(f => /_\d+\.json$/.test(f));
console.log(`Найдено ${files.length} сплитов`);

let ok = 0, skip = 0;
for (const f of files) {
  try {
    const d = JSON.parse(readFileSync(join(dir, f), "utf-8"));
    for (const photo of d.photos || []) {
      const name = photo.file_name || `unknown_${ok}`;
      const outName = name.replace(".jpg", ".json");
      writeFileSync(join(outDir, outName), JSON.stringify(photo, null, 2), "utf-8");
      ok++;
    }
  } catch (e) {
    console.log(`  ✗ ${f}: ${e.message}`);
    skip++;
  }
}

console.log(`Развёрнуто: ${ok} фото, ошибок: ${skip}`);
console.log(`Папка: ${outDir}`);