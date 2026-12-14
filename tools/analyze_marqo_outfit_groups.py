from pathlib import Path
import json
from collections import defaultdict, Counter

ROOT = Path(
    r"C:\Go\sisflow-learning-module-v2\datasets\marqo-polyvore\extracted\shard-00000"
)

METADATA = ROOT / "metadata.jsonl"


def base_outfit_id(item_id):
    """
    Пример:
        100060207_4 -> 100060207
    """
    if not item_id:
        return None

    parts = str(item_id).rsplit("_", 1)

    if len(parts) == 2 and parts[1].isdigit():
        return parts[0]

    return str(item_id)


groups = defaultdict(list)

with METADATA.open("r", encoding="utf-8") as f:
    for line in f:
        item = json.loads(line)

        item_id = item.get("item_id")
        category = item.get("category") or "UNKNOWN"
        text = item.get("text") or ""

        outfit_id = base_outfit_id(item_id)

        groups[outfit_id].append({
            "item_id": item_id,
            "category": category,
            "text": text,
        })


# ------------------------------------------------------------
# BASIC STATISTICS
# ------------------------------------------------------------

group_sizes = Counter(len(items) for items in groups.values())

print("=" * 70)
print("MARQO POLYVORE — OUTFIT GROUP ANALYSIS")
print("=" * 70)

print("TOTAL ITEMS:", sum(len(x) for x in groups.values()))
print("UNIQUE OUTFIT GROUPS:", len(groups))
print()

print("GROUP SIZE DISTRIBUTION:")
for size, count in sorted(group_sizes.items()):
    print(f"  {size:2d} items -> {count} groups")

print()

# ------------------------------------------------------------
# LARGEST GROUPS
# ------------------------------------------------------------

print("=" * 70)
print("LARGEST OUTFIT GROUPS")
print("=" * 70)

largest = sorted(
    groups.items(),
    key=lambda x: len(x[1]),
    reverse=True
)[:30]

for outfit_id, items in largest:
    print()
    print(f"[{outfit_id}] — {len(items)} items")

    for item in items:
        print(
            f"   {item['item_id']:20s} | "
            f"{item['category']:30s} | "
            f"{item['text']}"
        )


# ------------------------------------------------------------
# CATEGORY COMBINATIONS
# ------------------------------------------------------------

print()
print("=" * 70)
print("CATEGORY COMBINATIONS")
print("=" * 70)

combinations = Counter()

for items in groups.values():
    categories = tuple(
        sorted(set(item["category"] for item in items))
    )

    combinations[categories] += 1

for combo, count in combinations.most_common(50):
    print(f"{count:5d}  |  {' + '.join(combo)}")


# ------------------------------------------------------------
# GROUPS WITH CLOTHING + OTHER ITEMS
# ------------------------------------------------------------

clothing_keywords = {
    "Tops",
    "Tank Tops",
    "T-Shirts",
    "Blouses",
    "Jackets",
    "Coats",
    "Blazers",
    "Dresses",
    "Day Dresses",
    "Cocktail Dresses",
    "Gowns",
    "Skirts",
    "Knee Length Skirts",
    "Mini Skirts",
    "Long Skirts",
    "Pants",
    "Shorts",
    "Skinny Jeans",
    "Jeans",
    "Boyfriend Jeans",
    "Leggings",
    "Sweaters",
    "Cardigans",
    "Sweatshirts",
    "Vests",
    "Rompers",
    "Jumpsuits",
    "Tunics",
    "Camisoles",
    "Outerwear",
    "Clothing",
}

footwear_keywords = {
    "Pumps",
    "Ankle Booties",
    "Sandals",
    "Sneakers",
    "Flats",
    "Boots",
    "Loafers & Moccasins",
    "Knee High Boots",
    "Mid Calf Boots",
    "Oxfords",
    "Flip Flops",
    "Slippers",
    "Clogs",
    "Men's Shoes",
    "Men's Dress Shoes",
}

accessory_keywords = {
    "Necklaces",
    "Earrings",
    "Bracelets & Bangles",
    "Rings",
    "Shoulder Bags",
    "Clutches",
    "Handbags",
    "Tote Bags",
    "Backpacks",
    "Sunglasses",
    "Hats",
    "Scarves",
    "Belts",
    "Watches",
    "Hair Accessories",
    "Jewelry",
    "Wallets",
    "Bags",
    "Accessories",
}

interesting_groups = []

for outfit_id, items in groups.items():

    cats = {item["category"] for item in items}

    has_clothing = bool(cats & clothing_keywords)
    has_footwear = bool(cats & footwear_keywords)
    has_accessory = bool(cats & accessory_keywords)

    if has_clothing and (has_footwear or has_accessory):
        interesting_groups.append(
            (outfit_id, items)
        )


print()
print("=" * 70)
print("OUTFITS WITH CLOTHING + FOOTWEAR/ACCESSORIES")
print("=" * 70)

print("GROUPS:", len(interesting_groups))

for outfit_id, items in sorted(
    interesting_groups,
    key=lambda x: len(x[1]),
    reverse=True
)[:50]:

    print()
    print(f"[{outfit_id}] — {len(items)} items")

    for item in items:
        print(
            f"   {item['item_id']:20s} | "
            f"{item['category']:30s} | "
            f"{item['text']}"
        )


# ------------------------------------------------------------
# SAVE MACHINE-READABLE REPORT
# ------------------------------------------------------------

report = {
    "total_items": sum(len(x) for x in groups.values()),
    "unique_outfit_groups": len(groups),
    "group_size_distribution": {
        str(size): count
        for size, count in sorted(group_sizes.items())
    },
    "groups_with_clothing_and_footwear_or_accessories": len(
        interesting_groups
    ),
}

output = ROOT / "outfit-groups-report.json"

with output.open("w", encoding="utf-8") as f:
    json.dump(
        report,
        f,
        ensure_ascii=False,
        indent=2
    )

print()
print("=" * 70)
print("REPORT SAVED:")
print(output)
print("=" * 70)