import os
import pandas as pd
from io import BytesIO
from PIL import Image, ImageDraw

BASE = r"datasets\fashion-product-images-small\data"
OUT = r"datasets\fashion-product-images-small\sample-10"

os.makedirs(OUT, exist_ok=True)

files = [
    os.path.join(BASE, name)
    for name in os.listdir(BASE)
    if name.endswith(".parquet")
]

print("Reading parquet files...")

df = pd.concat(
    [pd.read_parquet(path) for path in files],
    ignore_index=True
)

print("TOTAL ROWS:", len(df))

sample = df.sample(10, random_state=42).reset_index(drop=True)

rows = []

sheet = Image.new("RGB", (600, 5 * 330), "white")
draw = ImageDraw.Draw(sheet)

for i, row in sample.iterrows():

    image_data = row["image"]

    if isinstance(image_data, dict):
        raw = image_data["bytes"]
    else:
        raw = image_data

    image = Image.open(BytesIO(raw)).convert("RGB")

    filename = f"{i + 1:02d}_id-{int(row['id'])}.jpg"
    image_path = os.path.join(OUT, filename)

    image.save(image_path, "JPEG", quality=95)

    preview = image.copy()
    preview.thumbnail((260, 260))

    x = (i % 2) * 300
    y = (i // 2) * 330

    sheet.paste(
        preview,
        (
            x + (260 - preview.width) // 2,
            y
        )
    )

    text = (
        f"{filename}\n"
        f"{row['articleType']} | {row['subCategory']}\n"
        f"{row['gender']} | {row['baseColour']}"
    )

    draw.text(
        (x, y + 265),
        text,
        fill=(0, 0, 0)
    )

    rows.append({
        "file": filename,
        "id": int(row["id"]),
        "gender": row["gender"],
        "subCategory": row["subCategory"],
        "articleType": row["articleType"],
        "baseColour": row["baseColour"],
        "productDisplayName": row["productDisplayName"],
        "width": image.width,
        "height": image.height,
    })

sheet_path = os.path.join(OUT, "contact-sheet-10.jpg")
sheet.save(sheet_path, "JPEG", quality=92)

manifest_path = os.path.join(OUT, "sample-10.csv")

pd.DataFrame(rows).to_csv(
    manifest_path,
    index=False,
    encoding="utf-8-sig"
)

print()
print("DONE")
print("OUTPUT:", OUT)
print("CONTACT SHEET:", sheet_path)
print("MANIFEST:", manifest_path)
print()

print(pd.DataFrame(rows).to_string(index=False))