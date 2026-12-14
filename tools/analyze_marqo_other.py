from __future__ import annotations

import json
from collections import Counter, defaultdict
from pathlib import Path


# ============================================================
# PATHS
# ============================================================

BASE = Path(r"C:\Go\sisflow-learning-module-v2")

INPUT = (
    BASE
    / "datasets"
    / "marqo-polyvore"
    / "extracted"
    / "shard-00000"
    / "metadata.jsonl"
)

OUTPUT_DIR = (
    BASE
    / "datasets"
    / "marqo-polyvore"
    / "extracted"
    / "shard-00000"
)

OUTPUT_JSON = OUTPUT_DIR / "marqo-other-analysis.json"
OUTPUT_TXT = OUTPUT_DIR / "marqo-other-analysis.txt"


# ============================================================
# SAME CLASSIFICATION LOGIC AS FILTER
# ============================================================

CATEGORY_FAMILIES = {
    "TOP": {
        "tops",
        "tank tops",
        "t-shirts",
        "t shirts",
        "tees",
        "shirts",
        "blouses",
        "tunics",
        "crop tops",
        "tube tops",
        "halter tops",
        "bodysuits",
        "sweaters",
        "sweatshirts",
        "cardigans",
        "pullovers",
        "hoodies",
        "knitwear",
    },

    "BOTTOM": {
        "bottoms",
        "pants",
        "jeans",
        "skinny jeans",
        "skirts",
        "knee length skirts",
        "mini skirts",
        "maxi skirts",
        "shorts",
        "leggings",
        "trousers",
        "wide leg pants",
        "skinny pants",
        "culottes",
    },

    "ONE_PIECE": {
        "all-body",
        "all body",
        "dresses",
        "day dresses",
        "cocktail dresses",
        "maxi dresses",
        "mini dresses",
        "midi dresses",
        "jumpsuits",
        "rompers",
        "playsuits",
    },

    "OUTERWEAR": {
        "outerwear",
        "jackets",
        "coats",
        "blazers",
        "vests",
        "parkas",
        "trench coats",
        "leather jackets",
        "bomber jackets",
        "denim jackets",
        "cardigans",
    },

    "FOOTWEAR": {
        "shoes",
        "pumps",
        "sandals",
        "sneakers",
        "boots",
        "ankle booties",
        "booties",
        "flats",
        "heels",
        "loafers",
        "mules",
        "wedges",
        "espadrilles",
        "platforms",
        "ballet flats",
    },

    "BAG": {
        "bags",
        "handbags",
        "shoulder bags",
        "tote bags",
        "clutches",
        "backpacks",
        "crossbody bags",
        "bucket bags",
        "satchels",
        "wallets",
        "purses",
    },

    "JEWELRY": {
        "jewellery",
        "jewelry",
        "necklaces",
        "earrings",
        "bracelets",
        "bracelets & bangles",
        "bangles",
        "rings",
        "brooches",
        "body jewelry",
    },

    "EYEWEAR": {
        "sunglasses",
        "eyeglasses",
        "glasses",
        "optical",
    },

    "HEADWEAR": {
        "hats",
        "caps",
        "beanies",
        "headwear",
        "hair accessories",
        "headbands",
    },

    "SCARF": {
        "scarves",
        "scarfs",
        "shawls",
        "wraps",
    },

    "BELT": {
        "belts",
        "waist belts",
    },

    "OTHER_WEARABLE": {
        "accessories",
        "hosiery",
        "socks",
        "stockings",
        "gloves",
        "underwear",
        "lingerie",
        "swimwear",
        "bikinis",
        "bras",
    },

    "BEAUTY": {
        "lipstick",
        "lip gloss",
        "makeup",
        "beauty products",
        "nail polish",
        "mascara",
        "fragrance",
        "perfume",
        "cosmetics",
        "skincare",
        "hair products",
    },

    "NON_WEARABLE": {
        "floral decor",
        "home decor",
        "decor",
        "drinkware",
        "tableware",
        "pets",
        "pet supplies",
        "food",
        "food storage",
        "stationery",
        "tech accessories",
        "electronics",
        "phone accessories",
        "phone cases",
        "toys",
        "books",
        "furniture",
        "home",
    },
}


def normalize(value: str | None) -> str:
    if not value:
        return ""

    value = str(value).strip().lower()

    for old, new in {
        "_": " ",
        "-": " ",
        "/": " ",
    }.items():
        value = value.replace(old, new)

    return " ".join(value.split())


def classify_category(
    category: str | None,
    text: str | None = None,
) -> str:

    cat = normalize(category)

    for family, values in CATEGORY_FAMILIES.items():
        if cat in values:
            return family

    text_norm = normalize(text)

    non_wearable_terms = (
        "floral decor",
        "home decor",
        "drinkware",
        "tech accessory",
        "phone case",
        "stationery",
        "pet ",
        "dog ",
        "cat ",
        "furniture",
    )

    if any(term in text_norm for term in non_wearable_terms):
        return "NON_WEARABLE"

    beauty_terms = (
        "lipstick",
        "lip gloss",
        "mascara",
        "nail polish",
        "fragrance",
        "perfume",
        "makeup",
        "cosmetic",
    )

    if any(term in text_norm for term in beauty_terms):
        return "BEAUTY"

    if any(
        term in text_norm
        for term in (
            "dress",
            "skirt",
            "jeans",
            "pants",
            "trouser",
            "blouse",
            "shirt",
            "top",
            "jacket",
            "coat",
            "blazer",
            "sweater",
            "cardigan",
            "hoodie",
            "sweatshirt",
            "shorts",
            "legging",
        )
    ):
        return "OTHER_WEARABLE"

    if any(
        term in text_norm
        for term in (
            "shoe",
            "boot",
            "sandal",
            "sneaker",
            "pump",
            "flat",
            "loafer",
        )
    ):
        return "FOOTWEAR"

    return "OTHER"


# ============================================================
# MAIN
# ============================================================

def main():

    if not INPUT.exists():
        raise FileNotFoundError(
            f"Input file not found:\n{INPUT}"
        )

    category_stats = Counter()
    text_stats = Counter()

    other_items = []

    total = 0
    other_count = 0

    # category -> examples
    examples_by_category = defaultdict(list)

    # first N unique text examples
    text_examples = defaultdict(list)

    # ========================================================
    # READ
    # ========================================================

    with INPUT.open(
        "r",
        encoding="utf-8",
    ) as f:

        for line in f:

            line = line.strip()

            if not line:
                continue

            item = json.loads(line)

            total += 1

            category = item.get("category")
            text = item.get("text")
            item_id = item.get("item_id")

            family = classify_category(
                category,
                text,
            )

            if family != "OTHER":
                continue

            other_count += 1

            category_norm = (
                category
                if category
                else "<EMPTY>"
            )

            text_norm = (
                text
                if text
                else "<EMPTY>"
            )

            category_stats[category_norm] += 1
            text_stats[text_norm] += 1

            record = {
                "item_id": item_id,
                "category": category,
                "text": text,
                "image": item.get("image"),
            }

            other_items.append(record)

            if len(
                examples_by_category[category_norm]
            ) < 10:

                examples_by_category[
                    category_norm
                ].append(record)

    # ========================================================
    # BUILD REPORT
    # ========================================================

    report = {
        "source": str(INPUT),

        "total_items": total,

        "other_items": other_count,

        "other_share": (
            other_count / total
            if total
            else 0
        ),

        "unique_other_categories": len(
            category_stats
        ),

        "category_distribution": [
            {
                "category": category,
                "count": count,
                "examples": examples_by_category[
                    category
                ],
            }
            for category, count
            in category_stats.most_common()
        ],

        "top_text_values": [
            {
                "text": text,
                "count": count,
            }
            for text, count
            in text_stats.most_common(300)
        ],

        "other_items": other_items,
    }

    # ========================================================
    # JSON
    # ========================================================

    with OUTPUT_JSON.open(
        "w",
        encoding="utf-8",
    ) as f:

        json.dump(
            report,
            f,
            ensure_ascii=False,
            indent=2,
        )

    # ========================================================
    # HUMAN-READABLE TXT
    # ========================================================

    lines = []

    lines.append("=" * 70)
    lines.append("MARQO POLYVORE — OTHER ANALYSIS")
    lines.append("=" * 70)
    lines.append("")

    lines.append(
        f"TOTAL ITEMS:              {total}"
    )

    lines.append(
        f"OTHER ITEMS:              {other_count}"
    )

    lines.append(
        f"OTHER SHARE:              "
        f"{other_count / total * 100:.2f}%"
        if total
        else "OTHER SHARE:              0%"
    )

    lines.append(
        f"UNIQUE OTHER CATEGORIES:  "
        f"{len(category_stats)}"
    )

    lines.append("")
    lines.append("-" * 70)
    lines.append("OTHER CATEGORY DISTRIBUTION")
    lines.append("-" * 70)

    for category, count in category_stats.most_common():

        lines.append("")
        lines.append(
            f"{category}  [{count}]"
        )

        for item in examples_by_category[
            category
        ]:

            lines.append(
                f"    {item['item_id']} | "
                f"{item.get('text')}"
            )

    lines.append("")
    lines.append("-" * 70)
    lines.append("TOP TEXT VALUES INSIDE OTHER")
    lines.append("-" * 70)

    for text, count in text_stats.most_common(300):

        lines.append(
            f"{count:5d} | {text}"
        )

    lines.append("")
    lines.append("-" * 70)
    lines.append("OUTPUT")
    lines.append("-" * 70)

    lines.append(str(OUTPUT_JSON))
    lines.append(str(OUTPUT_TXT))

    OUTPUT_TXT.write_text(
        "\n".join(lines),
        encoding="utf-8",
    )

    # ========================================================
    # CONSOLE
    # ========================================================

    print()
    print("=" * 70)
    print("MARQO POLYVORE — OTHER ANALYSIS")
    print("=" * 70)

    print()
    print(
        f"TOTAL ITEMS:              {total}"
    )

    print(
        f"OTHER ITEMS:              {other_count}"
    )

    print(
        f"OTHER SHARE:              "
        f"{other_count / total * 100:.2f}%"
        if total
        else "OTHER SHARE:              0%"
    )

    print(
        f"UNIQUE OTHER CATEGORIES:  "
        f"{len(category_stats)}"
    )

    print()
    print("-" * 70)
    print("TOP OTHER CATEGORIES")
    print("-" * 70)

    for category, count in category_stats.most_common(50):
        print(
            f"{count:5d}  {category}"
        )

    print()
    print("-" * 70)
    print("TOP TEXT VALUES")
    print("-" * 70)

    for text, count in text_stats.most_common(50):
        print(
            f"{count:5d}  {text}"
        )

    print()
    print("OUTPUT:")
    print(f"  {OUTPUT_JSON}")
    print(f"  {OUTPUT_TXT}")
    print()


if __name__ == "__main__":
    main()