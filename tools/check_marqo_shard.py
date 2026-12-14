from pathlib import Path
from collections import Counter
from PIL import Image

root = Path(r"C:\Go\sisflow-learning-module-v2\datasets\marqo-polyvore\extracted\shard-00000")
images = root / "images"

files = list(images.glob("*.jpg"))

sizes = []
dimensions = Counter()
bad = 0

for f in files:
    sizes.append(f.stat().st_size)

    try:
        with Image.open(f) as im:
            im.verify()

        with Image.open(f) as im:
            dimensions[im.size] += 1

    except Exception:
        bad += 1

total = sum(sizes)

print("=" * 60)
print("MARQO POLYVORE — SHARD 00000")
print("=" * 60)

print("FILES:", len(files))
print("BAD:", bad)

print(
    "TOTAL MB:",
    round(total / 1024 / 1024, 2)
)

print(
    "SIZE KB:",
    "min=", round(min(sizes) / 1024, 1),
    "max=", round(max(sizes) / 1024, 1),
    "avg=", round(sum(sizes) / len(sizes) / 1024, 1)
)

print()
print("DIMENSIONS:")

for size, count in dimensions.most_common(30):
    print(f"  {size}: {count}")