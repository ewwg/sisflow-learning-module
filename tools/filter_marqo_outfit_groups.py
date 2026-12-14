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

OUTPUT_JSONL = OUTPUT_DIR / "clean-outfit-groups.jsonl"
OUTPUT_REPORT = OUTPUT_DIR / "clean-outfit-groups-report.json"


# ============================================================
# CATEGORY CLASSIFICATION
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


# ============================================================
# NORMALIZATION
# ============================================================

def normalize(value: str | None) -> str:
    if not value:
        return ""

    value = str(value).strip().lower()

    replacements = {
        "_": " ",
        "-": " ",
        "/": " ",
    }

    for old, new in replacements.items():
        value = value.replace(old, new)

    return " ".join(value.split())


def classify_category(category: str | None, text: str | None = None) -> str:
    """
    First classify by exact normalized category.
    Then use conservative text fallback.
    """

    cat = normalize(category)

    for family, values in CATEGORY_FAMILIES.items():
        if cat in values:
            return family

    # --------------------------------------------------------
    # Conservative fallback from text
    # --------------------------------------------------------

    text_norm = normalize(text)

    # Strong non-wearable signals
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

    # Clothing fallback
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
# GROUP ID
# ============================================================

def get_group_id(item_id: str) -> str:
    """
    Marqo item IDs look like:

        100002074_1

    Group ID:

        100002074
    """

    item_id = str(item_id)

    if "_" in item_id:
        return item_id.split("_", 1)[0]

    return item_id


# ============================================================
# OUTFIT LOGIC
# ============================================================

CORE_FAMILIES = {
    "TOP",
    "BOTTOM",
    "ONE_PIECE",
    "OUTERWEAR",
}

SUPPORTING_FAMILIES = {
    "FOOTWEAR",
    "BAG",
    "JEWELRY",
    "EYEWEAR",
    "HEADWEAR",
    "SCARF",
    "BELT",
    "OTHER_WEARABLE",
}


def has_clothing(items: list[dict]) -> bool:
    return any(
        item["family"] in CORE_FAMILIES
        for item in items
    )


def has_footwear(items: list[dict]) -> bool:
    return any(
        item["family"] == "FOOTWEAR"
        for item in items
    )


def get_composition(items: list[dict]) -> str:
    families = {item["family"] for item in items}

    has_one_piece = "ONE_PIECE" in families
    has_top = "TOP" in families
    has_bottom = "BOTTOM" in families
    has_outerwear = "OUTERWEAR" in families
    has_footwear = "FOOTWEAR" in families

    if has_one_piece:
        if has_outerwear and has_footwear:
            return "ONE_PIECE + OUTERWEAR + FOOTWEAR"

        if has_outerwear:
            return "ONE_PIECE + OUTERWEAR"

        if has_footwear:
            return "ONE_PIECE + FOOTWEAR"

        return "ONE_PIECE"

    if has_top and has_bottom:
        if has_outerwear and has_footwear:
            return "TOP + BOTTOM + OUTERWEAR + FOOTWEAR"

        if has_outerwear:
            return "TOP + BOTTOM + OUTERWEAR"

        if has_footwear:
            return "TOP + BOTTOM + FOOTWEAR"

        return "TOP + BOTTOM"

    if has_top and has_footwear:
        return "TOP + FOOTWEAR"

    if has_bottom and has_footwear:
        return "BOTTOM + FOOTWEAR"

    if has_top:
        return "TOP"

    if has_bottom:
        return "BOTTOM"

    if has_outerwear:
        return "OUTERWEAR"

    return "OTHER"


def evaluate_group(group_id: str, raw_items: list[dict]) -> dict:
    classified = []

    for item in raw_items:
        family = classify_category(
            item.get("category"),
            item.get("text"),
        )

        classified.append(
            {
                "item_id": item.get("item_id"),
                "category": item.get("category"),
                "text": item.get("text"),
                "family": family,
                "image": item.get("image"),
            }
        )

    wearable = [
        item
        for item in classified
        if item["family"] not in {
            "BEAUTY",
            "NON_WEARABLE",
            "OTHER",
        }
    ]

    excluded = [
        item
        for item in classified
        if item["family"] in {
            "BEAUTY",
            "NON_WEARABLE",
            "OTHER",
        }
    ]

    core = [
        item
        for item in wearable
        if item["family"] in CORE_FAMILIES
    ]

    accessories = [
        item
        for item in wearable
        if item["family"] in SUPPORTING_FAMILIES
    ]

    composition = get_composition(wearable)

    # --------------------------------------------------------
    # Quality classification
    # --------------------------------------------------------

    quality_flags = []

    if excluded:
        quality_flags.append("HAS_EXCLUDED_ITEMS")

    if len(core) == 0:
        quality_flags.append("NO_CORE_CLOTHING")

    if len(core) > 4:
        quality_flags.append("MANY_CORE_ITEMS")

    if len(accessories) > 5:
        quality_flags.append("MANY_ACCESSORIES")

    # --------------------------------------------------------
    # Strict clean outfit
    #
    # Must have:
    #   clothing
    #   footwear
    # and no excluded/noise items
    # --------------------------------------------------------

    strict_clean = (
        len(excluded) == 0
        and has_clothing(wearable)
        and has_footwear(wearable)
    )

    # --------------------------------------------------------
    # Clean composition
    #
    # Accept:
    #   ONE_PIECE + footwear
    #   TOP + BOTTOM + footwear
    #   with optional outerwear/accessories
    # --------------------------------------------------------

    valid_composition = composition in {
        "ONE_PIECE + FOOTWEAR",
        "ONE_PIECE + OUTERWEAR + FOOTWEAR",
        "TOP + BOTTOM + FOOTWEAR",
        "TOP + BOTTOM + OUTERWEAR + FOOTWEAR",
    }

    clean_outfit = strict_clean and valid_composition

    return {
        "group_id": group_id,
        "group_size": len(raw_items),
        "items": classified,
        "wearable_items": wearable,
        "core_items": core,
        "accessory_items": accessories,
        "excluded_items": excluded,
        "composition": composition,
        "quality_flags": quality_flags,
        "strict_clean": strict_clean,
        "clean_outfit": clean_outfit,
    }


# ============================================================
# MAIN
# ============================================================

def main():
    if not INPUT.exists():
        raise FileNotFoundError(
            f"Input file not found:\n{INPUT}"
        )

    groups = defaultdict(list)

    total_items = 0

    # --------------------------------------------------------
    # Read metadata
    # --------------------------------------------------------

    with INPUT.open(
        "r",
        encoding="utf-8",
    ) as f:

        for line in f:
            line = line.strip()

            if not line:
                continue

            item = json.loads(line)

            item_id = item.get("item_id")

            if not item_id:
                continue

            group_id = get_group_id(item_id)

            groups[group_id].append(item)

            total_items += 1

    print()
    print("=" * 70)
    print("MARQO POLYVORE OUTFIT FILTER")
    print("=" * 70)
    print()

    print(f"TOTAL ITEMS:         {total_items}")
    print(f"UNIQUE GROUPS:       {len(groups)}")

    # --------------------------------------------------------
    # Evaluate
    # --------------------------------------------------------

    results = []

    strict_clean_count = 0
    clean_outfit_count = 0

    group_size_counter = Counter()
    composition_counter = Counter()
    family_counter = Counter()
    excluded_counter = Counter()

    for group_id, items in groups.items():

        result = evaluate_group(
            group_id,
            items,
        )

        results.append(result)

        group_size_counter[len(items)] += 1

        composition_counter[
            result["composition"]
        ] += 1

        if result["strict_clean"]:
            strict_clean_count += 1

        if result["clean_outfit"]:
            clean_outfit_count += 1

        for item in result["items"]:
            family_counter[
                item["family"]
            ] += 1

        for item in result["excluded_items"]:
            excluded_counter[
                item["family"]
            ] += 1

    # --------------------------------------------------------
    # Sort clean outfits first
    # --------------------------------------------------------

    results.sort(
        key=lambda x: (
            not x["clean_outfit"],
            not x["strict_clean"],
            x["group_id"],
        )
    )

    # --------------------------------------------------------
    # Write JSONL
    # --------------------------------------------------------

    with OUTPUT_JSONL.open(
        "w",
        encoding="utf-8",
    ) as f:

        for result in results:
            f.write(
                json.dumps(
                    result,
                    ensure_ascii=False,
                )
                + "\n"
            )

    # --------------------------------------------------------
    # Report
    # --------------------------------------------------------

    report = {
        "source": str(INPUT),
        "total_items": total_items,
        "unique_groups": len(groups),

        "strict_clean_groups": strict_clean_count,
        "clean_outfit_groups": clean_outfit_count,

        "clean_outfit_share": (
            clean_outfit_count / len(groups)
            if groups
            else 0
        ),

        "group_size_distribution": dict(
            sorted(group_size_counter.items())
        ),

        "composition_distribution": dict(
            composition_counter.most_common()
        ),

        "family_distribution": dict(
            family_counter.most_common()
        ),

        "excluded_item_distribution": dict(
            excluded_counter.most_common()
        ),

        "classification_families": sorted(
            CATEGORY_FAMILIES.keys()
        ),

        "clean_outfit_rules": {
            "no_excluded_items": True,
            "requires_core_clothing": True,
            "requires_footwear": True,
            "allowed_compositions": [
                "ONE_PIECE + FOOTWEAR",
                "ONE_PIECE + OUTERWEAR + FOOTWEAR",
                "TOP + BOTTOM + FOOTWEAR",
                "TOP + BOTTOM + OUTERWEAR + FOOTWEAR",
            ],
        },
    }

    with OUTPUT_REPORT.open(
        "w",
        encoding="utf-8",
    ) as f:

        json.dump(
            report,
            f,
            ensure_ascii=False,
            indent=2,
        )

    # --------------------------------------------------------
    # Console report
    # --------------------------------------------------------

    print()
    print("-" * 70)
    print("RESULT")
    print("-" * 70)

    print(
        f"STRICT CLEAN GROUPS: {strict_clean_count}"
    )

    print(
        f"CLEAN OUTFIT GROUPS: {clean_outfit_count}"
    )

    if groups:
        print(
            f"CLEAN SHARE:         "
            f"{clean_outfit_count / len(groups) * 100:.1f}%"
        )

    print()
    print("COMPOSITIONS:")

    for composition, count in composition_counter.most_common():
        print(
            f"  {composition:40s} {count}"
        )

    print()
    print("EXCLUDED ITEMS:")

    for family, count in excluded_counter.most_common():
        print(
            f"  {family:25s} {count}"
        )

    print()
    print("OUTPUT:")
    print(f"  {OUTPUT_JSONL}")
    print(f"  {OUTPUT_REPORT}")
    print()

    print("=" * 70)


if __name__ == "__main__":
    main()