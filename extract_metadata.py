import argparse
import json
import math
from pathlib import Path

import pandas as pd


# ------------------------------------------------------------
# JSON SAFE
# ------------------------------------------------------------

def sanitize(value):
    """
    Преобразует значение Parquet в JSON-safe структуру.

    ВАЖНО:
    binary/image данные НЕ сохраняются.
    Вместо них сохраняется информация о бинарном объекте.
    """

    if value is None:
        return None

    # NaN / NaT
    try:
        if pd.isna(value):
            return None
    except (TypeError, ValueError):
        pass

    # bytes
    if isinstance(value, (bytes, bytearray, memoryview)):
        return {
            "_type": "binary",
            "available": True,
            "size": len(value),
        }

    # dict
    if isinstance(value, dict):
        result = {}

        for key, val in value.items():
            result[str(key)] = sanitize(val)

        return result

    # list / tuple
    if isinstance(value, (list, tuple)):
        return [sanitize(v) for v in value]

    # numpy / pandas scalar
    if hasattr(value, "item"):
        try:
            return sanitize(value.item())
        except (ValueError, TypeError):
            pass

    # primitive
    if isinstance(value, (str, int, float, bool)):
        if isinstance(value, float) and math.isnan(value):
            return None

        return value

    # fallback
    return str(value)


# ------------------------------------------------------------
# COLUMN HELPERS
# ------------------------------------------------------------

def looks_like_image_column(column_name):
    """
    Определяет поля, которые потенциально содержат изображения.
    """

    name = column_name.lower()

    image_names = {
        "image",
        "images",
        "photo",
        "photos",
        "picture",
        "pictures",
    }

    return (
        name in image_names
        or name.endswith("_image")
        or name.endswith("_images")
        or name.endswith("_photo")
        or name.endswith("_photos")
    )


def looks_like_binary_column(column_name):
    """
    Известные бинарные поля.
    """

    name = column_name.lower()

    binary_names = {
        "image",
        "images",
        "photo",
        "photos",
        "picture",
        "pictures",
        "mask",
        "mask_overlay",
    }

    return name in binary_names


# ------------------------------------------------------------
# DATASET SCHEMA
# ------------------------------------------------------------

def build_schema(df):
    schema = []

    for column in df.columns:
        dtype = str(df[column].dtype)

        schema.append({
            "field": column,
            "dtype": dtype,
            "possible_image": looks_like_image_column(column),
            "possible_binary": looks_like_binary_column(column),
        })

    return schema


# ------------------------------------------------------------
# PROCESS ONE PARQUET
# ------------------------------------------------------------

def process_parquet(
    parquet_path,
    datasets_root,
    output_root,
    count=None,
    skip_existing=False,
):
    print()
    print("=" * 80)
    print(f"PARQUET: {parquet_path}")
    print("=" * 80)

    # --------------------------------------------------------
    # Dataset name
    # --------------------------------------------------------

    relative = parquet_path.relative_to(datasets_root)

    dataset_name = relative.parts[0]

    parquet_name = parquet_path.stem

    output_dir = (
        output_root
        / dataset_name
        / parquet_name
    )

    output_dir.mkdir(
        parents=True,
        exist_ok=True,
    )

    metadata_path = output_dir / "metadata.json"
    schema_path = output_dir / "schema.json"

    # --------------------------------------------------------
    # Skip
    # --------------------------------------------------------

    if skip_existing and metadata_path.exists():
        print(f"SKIP: {metadata_path}")
        return

    # --------------------------------------------------------
    # Read parquet
    # --------------------------------------------------------

    print("Reading parquet...")

    df = pd.read_parquet(parquet_path)

    total_rows = len(df)

    if count is not None:
        df = df.iloc[:count]

    print(f"Rows in parquet: {total_rows}")
    print(f"Rows processing: {len(df)}")
    print(f"Columns: {len(df.columns)}")

    # --------------------------------------------------------
    # Schema
    # --------------------------------------------------------

    schema = {
        "dataset": dataset_name,
        "parquet": parquet_path.name,
        "source": str(parquet_path),
        "total_rows": total_rows,
        "processed_rows": len(df),
        "columns": build_schema(df),
    }

    # --------------------------------------------------------
    # Records
    # --------------------------------------------------------

    records = []

    for row_number, (_, row) in enumerate(df.iterrows(), start=1):

        # ----------------------------------------------------
        # Existing photo
        # ----------------------------------------------------

        photo_name = f"{row_number:03d}.jpg"

        photo_path = output_dir / photo_name

        record = {
            "record_id": row_number,

            # связь с уже существующим фото
            "photo": photo_name,
            "photo_exists": photo_path.exists(),

            # источник
            "source": {
                "dataset": dataset_name,
                "parquet": parquet_path.name,
                "row": row_number,
            },

            # все поля parquet
            "fields": {},
        }

        # ----------------------------------------------------
        # All columns
        # ----------------------------------------------------

        for column in df.columns:

            value = row[column]

            # Image columns:
            # байты не сохраняем.
            #
            # Основная фотография уже связана через "photo".
            #
            # Остальная информация об image сохраняется
            # через sanitize().
            if looks_like_image_column(column):

                sanitized = sanitize(value)

                record["fields"][column] = sanitized

            else:

                record["fields"][column] = sanitize(value)

        records.append(record)

    # --------------------------------------------------------
    # Metadata
    # --------------------------------------------------------

    metadata = {
        "format": "sisflow-parquet-metadata-v1",

        "dataset": dataset_name,

        "parquet": {
            "file": parquet_path.name,
            "path": str(parquet_path),
            "total_rows": total_rows,
            "processed_rows": len(records),
        },

        "photo_linking": {
            "method": "row_number",
            "filename_pattern": "NNN.jpg",
            "example": "001.jpg",
            "images_are_not_copied": True,
        },

        "records": records,
    }

    # --------------------------------------------------------
    # Write metadata
    # --------------------------------------------------------

    with metadata_path.open(
        "w",
        encoding="utf-8",
    ) as f:

        json.dump(
            metadata,
            f,
            ensure_ascii=False,
            indent=2,
        )

    # --------------------------------------------------------
    # Write schema
    # --------------------------------------------------------

    with schema_path.open(
        "w",
        encoding="utf-8",
    ) as f:

        json.dump(
            schema,
            f,
            ensure_ascii=False,
            indent=2,
        )

    print()
    print(f"OK")
    print(f"Metadata: {metadata_path}")
    print(f"Schema:   {schema_path}")

    existing_photos = sum(
        1
        for record in records
        if record["photo_exists"]
    )

    print(
        f"Existing photos: "
        f"{existing_photos}/{len(records)}"
    )


# ------------------------------------------------------------
# MAIN
# ------------------------------------------------------------

def main():

    parser = argparse.ArgumentParser(
        description=(
            "Extract metadata from all Parquet files "
            "without copying images."
        )
    )

    parser.add_argument(
        "datasets",
        type=Path,
        help="Root DATASETS directory",
    )

    parser.add_argument(
        "output",
        type=Path,
        help="Root EXTRACTED directory",
    )

    parser.add_argument(
        "-n",
        "--count",
        type=int,
        default=None,
        help="Process only first N rows from each parquet",
    )

    parser.add_argument(
        "--all",
        action="store_true",
        help="Process all rows",
    )

    parser.add_argument(
        "--skip-existing",
        action="store_true",
        help="Skip parquet if metadata.json already exists",
    )

    args = parser.parse_args()

    datasets_root = args.datasets.resolve()
    output_root = args.output.resolve()

    # --------------------------------------------------------
    # Validation
    # --------------------------------------------------------

    if not datasets_root.exists():
        raise SystemExit(
            f"ERROR: datasets directory does not exist:\n"
            f"{datasets_root}"
        )

    # --all имеет приоритет
    count = None if args.all else args.count

    # --------------------------------------------------------
    # Find parquet files
    # --------------------------------------------------------

    parquet_files = sorted(
        datasets_root.rglob("*.parquet")
    )

    print()
    print(f"Datasets root: {datasets_root}")
    print(f"Output root:   {output_root}")
    print(f"Parquet files: {len(parquet_files)}")

    if count is None:
        print("Rows:          ALL")
    else:
        print(f"Rows:          first {count}")

    # --------------------------------------------------------
    # Process
    # --------------------------------------------------------

    for parquet_path in parquet_files:

        process_parquet(
            parquet_path=parquet_path,
            datasets_root=datasets_root,
            output_root=output_root,
            count=count,
            skip_existing=args.skip_existing,
        )

    print()
    print("=" * 80)
    print("DONE")
    print("=" * 80)


if __name__ == "__main__":
    main()

