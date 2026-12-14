import { readFileSync, writeFileSync, existsSync } from "fs";

const dir = "C:/Go/sisflow-learning-module-v2/EXTRACTED/clothing-described/train-00000-of-00004/JSONS";

const collections = [
  "281-288.json",
  "289-296.json",
  "297-304.json",
  // 305-312 уже разрезан
];

for (const name of collections) {
  const src = `${dir}/${name}`;
  if (!existsSync(src)) {
    console.log(`пропуск: ${name} не найден`);
    continue;
  }

  const raw = readFileSync(src, "utf-8");
  const marker = '"file_name":';
  const positions = [];
  let i = 0;
  while ((i = raw.indexOf(marker, i)) !== -1) {
    positions.push(i);
    i++;
  }

  console.log(`\n${name}: найдено ${positions.length} фото`);
  const baseName = name.replace(".json", "");

  for (let n = 0; n < positions.length; n++) {
    const start = positions[n];
    const end = n + 1 < positions.length ? positions[n + 1] : raw.length;

    const blockStart = raw.lastIndexOf("{", start);
    const blockEnd = n + 1 < positions.length
      ? raw.lastIndexOf("{", end)
      : raw.lastIndexOf("}", raw.length);

    const chunk = raw.slice(blockStart, blockEnd);
    const wrapped = `{"schema_version":5,"photos":[${chunk}]}`;

    const outPath = `${dir}/${baseName}_${String(n).padStart(2, "0")}.json`;
    writeFileSync(outPath, wrapped, "utf-8");
    console.log(`  ${outPath} (${chunk.length} chars)`);
  }
}