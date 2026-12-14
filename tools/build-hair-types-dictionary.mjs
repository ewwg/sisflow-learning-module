import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { figaroContent } from "../web/js/content/fashion/hair-types/figaro.js";


const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);


const outputFile = path.resolve(
    __dirname,
    "../web/js/content/fashion/hair-types/dictionary/data.js"
);


const terms = {
    straight: {
        term: "Прямые волосы",
        description:
            "Волосы преимущественно сохраняют прямую форму без выраженного завитка.",
    },

    wavy: {
        term: "Волнистые волосы",
        description:
            "Волосы образуют заметные волны без выраженных спиральных завитков.",
    },

    curly: {
        term: "Кудрявые волосы",
        description:
            "Волосы образуют выраженные завитки или спирали.",
    },

    kinky: {
        term: "Очень кудрявые волосы",
        description:
            "Волосы имеют очень плотный и выраженный завиток.",
    },

    braids: {
        term: "Косы",
        description:
            "Волосы собраны в отдельные сплетённые пряди.",
    },

    dreadlocks: {
        term: "Дреды",
        description:
            "Волосы сформированы в плотные отдельные пряди характерной цилиндрической формы.",
    },

    "short-men": {
        term: "Короткая мужская стрижка",
        description:
            "Короткая стрижка с небольшой длиной волос.",
    },
};


const groups = {};

for (const screen of figaroContent.screens) {

    const source = screen.source;

    if (!source) {
        continue;
    }

    const label = source.original_label;

    if (!terms[label]) {
        continue;
    }

    const image = screen.data?.image;

    if (!image) {
        continue;
    }

    if (!groups[label]) {
        groups[label] = [];
    }

    if (!groups[label].includes(image)) {
        groups[label].push(image);
    }
}


const dictionary = Object.entries(terms)
    .map(([id, meta]) => ({
        id,
        term: meta.term,
        description: meta.description,
        images: groups[id] || [],
    }))
    .filter(item => item.images.length > 0);


const output = `export const hairTypesDictionary = ${JSON.stringify(
    dictionary,
    null,
    4
)};
`;


fs.writeFileSync(
    outputFile,
    output,
    "utf8"
);


console.log(
    `Словарь создан: ${outputFile}`
);

console.log(
    `Терминов: ${dictionary.length}`
);

for (const item of dictionary) {
    console.log(
        `${item.term}: ${item.images.length} фото`
    );
}