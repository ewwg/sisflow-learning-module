import io
import json
from pathlib import Path

import pandas as pd
from PIL import Image


BASE = Path(
    r"C:\Go\sisflow-learning-module-v2\datasets\marqo-polyvore"
)

PARQUET = BASE / "data" / "data-00000-of-00006.parquet"

OUT = BASE / "extracted" / "shard-00000"

IMAGES = OUT / "images"
JSONL = OUT / "metadata.jsonl"
REPORT = OUT / "report.json"


def extract_image_bytes(image_data):
    """
    Marqo Polyvore stores image as:

    {
        "bytes": b"...",
        "path": "1.jpg"
    }
    """

    if isinstance(image_data, dict):
        image_data = image_data.get("bytes")

    if isinstance(image_data, memoryview):
        image_data = image_data.tobytes()

    elif isinstance(image_data, bytearray):
        image_data = bytes(image_data)

    if not isinstance(image_data, bytes):
        raise TypeError(
            f"Expected bytes, got {type(image_data).__name__}"
        )

    if not image_data:
        raise ValueError("Image bytes are empty")

    return image_data


def safe_filename(value):
    """
    Keep filenames Windows-safe.
    """
    value = str(value)

    forbidden = '<>:"/\\|?*'

    for char in forbidden:
        value = value.replace(char, "_")

    return value


def main():

    print("========================================")
    print("MARQO POLYVORE SHARD EXTRACTOR")
    print("========================================")
    print()

    if not PARQUET.exists():
        raise FileNotFoundError(
            f"Parquet not found:\n{PARQUET}"
        )

    OUT.mkdir(
        parents=True,
        exist_ok=True
    )

    IMAGES.mkdir(
        parents=True,
        exist_ok=True
    )

    print("Reading parquet...")

    df = pd.read_parquet(PARQUET)

    total = len(df)

    print(f"Rows: {total}")
    print()

    extracted = 0
    existing = 0
    errors = 0

    categories = {}

    with open(
        JSONL,
        "w",
        encoding="utf-8"
    ) as meta_out:

        for index, row in df.iterrows():

            item_id = str(row["item_ID"])
            category = str(
                row["category"]
                or "unknown"
            )
            text = str(
                row["text"]
                or ""
            )

            image_data = row["image"]

            try:

                # --------------------------------------
                # FILENAME
                # --------------------------------------

                filename = safe_filename(
                    item_id
                ) + ".jpg"

                image_path = (
                    IMAGES / filename
                )

                # --------------------------------------
                # IMAGE
                # --------------------------------------

                if image_path.exists():

                    existing += 1

                else:

                    image_bytes = (
                        extract_image_bytes(
                            image_data
                        )
                    )

                    image = Image.open(
                        io.BytesIO(
                            image_bytes
                        )
                    )

                    image = image.convert(
                        "RGB"
                    )

                    image.save(
                        image_path,
                        "JPEG",
                        quality=95
                    )

                    extracted += 1

                # --------------------------------------
                # METADATA
                # --------------------------------------

                record = {
                    "item_id": item_id,
                    "image": str(
                        image_path.relative_to(OUT)
                    ).replace("\\", "/"),
                    "category": category,
                    "text": text
                }

                meta_out.write(
                    json.dumps(
                        record,
                        ensure_ascii=False
                    ) + "\n"
                )

                categories[category] = (
                    categories.get(category, 0) + 1
                )

            except Exception as e:

                errors += 1

                print(
                    f"ERROR {item_id}: {e}"
                )

            # ------------------------------------------
            # PROGRESS
            # ------------------------------------------

            if (index + 1) % 500 == 0:

                print(
                    f"{index + 1}/{total} | "
                    f"extracted={extracted} | "
                    f"existing={existing} | "
                    f"errors={errors}"
                )

    # --------------------------------------------------
    # REPORT
    # --------------------------------------------------

    report = {
        "source": "Marqo/polyvore",
        "shard": "data-00000-of-00006.parquet",
        "source_rows": total,
        "extracted": extracted,
        "existing": existing,
        "errors": errors,
        "categories_count": len(categories),
        "categories": categories
    }

    with open(
        REPORT,
        "w",
        encoding="utf-8"
    ) as f:

        json.dump(
            report,
            f,
            ensure_ascii=False,
            indent=2
        )

    # --------------------------------------------------
    # FINAL
    # --------------------------------------------------

    print()
    print("========================================")
    print("DONE")
    print("========================================")

    print(f"SOURCE:    {total}")
    print(f"EXTRACTED: {extracted}")
    print(f"EXISTING:  {existing}")
    print(f"ERRORS:    {errors}")
    print(
        f"CATEGORIES: {len(categories)}"
    )

    print()
    print("OUTPUT:")
    print(OUT)


if __name__ == "__main__":
    main()