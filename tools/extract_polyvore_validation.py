import json
import io
from pathlib import Path

import pandas as pd
from PIL import Image


BASE = Path(r"C:\Go\sisflow-learning-module-v2\datasets\polyvore-outfits")

PARQUET = BASE / "data" / "validation.parquet"
METADATA = BASE / "polyvore_item_metadata.json"

OUT = BASE / "polyvore-validation"
IMAGES = OUT / "images"
REPORT = OUT / "report.json"
JSONL = OUT / "metadata.jsonl"


def extract_image_bytes(image_data):
    """
    Polyvore parquet stores image as a dict:

    {
        "bytes": b"...",
        "path": "114380093.jpg"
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
            f"Expected image bytes, got {type(image_data).__name__}"
        )

    if not image_data:
        raise ValueError("Image bytes are empty")

    return image_data


def main():

    print("========================================")
    print("POLYVORE VALIDATION EXTRACTOR")
    print("========================================")
    print()

    # --------------------------------------------------
    # CHECK INPUT FILES
    # --------------------------------------------------

    if not PARQUET.exists():
        raise FileNotFoundError(
            f"Parquet not found:\n{PARQUET}"
        )

    if not METADATA.exists():
        raise FileNotFoundError(
            f"Metadata not found:\n{METADATA}"
        )

    # --------------------------------------------------
    # CREATE OUTPUT
    # --------------------------------------------------

    OUT.mkdir(parents=True, exist_ok=True)
    IMAGES.mkdir(parents=True, exist_ok=True)

    # --------------------------------------------------
    # READ PARQUET
    # --------------------------------------------------

    print("Reading parquet...")
    df = pd.read_parquet(PARQUET)

    print(f"Rows: {len(df)}")

    # --------------------------------------------------
    # READ METADATA
    # --------------------------------------------------

    print("Reading metadata...")

    with open(METADATA, "r", encoding="utf-8") as f:
        metadata = json.load(f)

    print(f"Metadata items: {len(metadata)}")
    print()

    # --------------------------------------------------
    # COUNTERS
    # --------------------------------------------------

    total = len(df)

    extracted = 0
    existing = 0
    skipped = 0
    errors = 0

    categories = {}

    # --------------------------------------------------
    # WRITE JSONL
    # --------------------------------------------------

    with open(JSONL, "w", encoding="utf-8") as meta_out:

        for index, row in df.iterrows():

            item_id = str(row["item_id"])

            # ------------------------------------------
            # METADATA
            # ------------------------------------------

            info = metadata.get(item_id)

            if not info:
                skipped += 1

                print(
                    f"SKIP {item_id}: metadata not found"
                )

                continue

            category = (
                info.get("semantic_category")
                or "unknown"
            )

            category_id = (
                info.get("category_id")
                or ""
            )

            url_name = (
                info.get("url_name")
                or ""
            )

            # ------------------------------------------
            # CATEGORY DIRECTORY
            # ------------------------------------------

            category_dir = IMAGES / category
            category_dir.mkdir(
                parents=True,
                exist_ok=True
            )

            image_path = (
                category_dir /
                f"{item_id}.jpg"
            )

            try:

                # --------------------------------------
                # EXTRACT IMAGE
                # --------------------------------------

                if image_path.exists():

                    existing += 1

                else:

                    image_data = extract_image_bytes(
                        row["image"]
                    )

                    image = Image.open(
                        io.BytesIO(image_data)
                    )

                    image = image.convert("RGB")

                    image.save(
                        image_path,
                        "JPEG",
                        quality=95
                    )

                    extracted += 1

                # --------------------------------------
                # JSONL RECORD
                # --------------------------------------

                record = {
                    "item_id": item_id,
                    "image": str(
                        image_path.relative_to(OUT)
                    ).replace("\\", "/"),
                    "category": category,
                    "category_id": category_id,
                    "url_name": url_name
                }

                meta_out.write(
                    json.dumps(
                        record,
                        ensure_ascii=False
                    ) + "\n"
                )

                # --------------------------------------
                # CATEGORY COUNTER
                # --------------------------------------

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
                    f"skipped={skipped} | "
                    f"errors={errors}"
                )

    # --------------------------------------------------
    # REPORT
    # --------------------------------------------------

    report = {
        "source": "polyvore-outfits",
        "split": "validation",
        "source_rows": total,
        "extracted": extracted,
        "existing": existing,
        "skipped": skipped,
        "errors": errors,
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
    # FINAL OUTPUT
    # --------------------------------------------------

    print()
    print("========================================")
    print("DONE")
    print("========================================")

    print(f"SOURCE:    {total}")
    print(f"EXTRACTED: {extracted}")
    print(f"EXISTING:  {existing}")
    print(f"SKIPPED:   {skipped}")
    print(f"ERRORS:    {errors}")

    print()
    print("CATEGORIES:")

    for category, count in sorted(
        categories.items(),
        key=lambda x: -x[1]
    ):

        print(
            f"{category:15} {count}"
        )

    print()
    print(f"OUTPUT:")
    print(OUT)


if __name__ == "__main__":
    main()