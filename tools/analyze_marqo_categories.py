from pathlib import Path
import json
from collections import Counter, defaultdict

root = Path(
    r"C:\Go\sisflow-learning-module-v2\datasets\marqo-polyvore\extracted\shard-00000"
)

metadata_file = root / "metadata.jsonl"

categories = Counter()
examples = defaultdict(list)

with metadata_file.open("r", encoding="utf-8") as f:
    for line in f:
        item = json.loads(line)

        category = item.get("category") or "UNKNOWN"
        categories[category] += 1

        if len(examples[category]) < 3:
            examples[category].append({
                "item_id": item.get("item_id"),
                "text": item.get("text"),
                "image": item.get("image"),
            })

print("=" * 70)
print("MARQO POLYVORE — CATEGORY ANALYSIS")
print("=" * 70)

print("TOTAL ITEMS:", sum(categories.values()))
print("CATEGORIES:", len(categories))
print()

for category, count in categories.most_common():
    print(f"{count:5d}  {category}")

print()
print("=" * 70)
print("TOP CATEGORY EXAMPLES")
print("=" * 70)

for category, count in categories.most_common(50):
    print()
    print(f"[{category}] — {count}")

    for ex in examples[category]:
        print("   ", ex["item_id"], "|", ex["text"])