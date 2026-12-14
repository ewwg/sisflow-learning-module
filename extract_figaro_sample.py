from pathlib import Path

import pandas as pd


ROOT = Path(__file__).resolve().parent
PARQUET = ROOT / "datasets" / "figaro1k" / "data" / "train-00000-of-00001.parquet"
OUT = ROOT / "datasets" / "figaro1k" / "sample-50"

COUNT = 50


def main():
    OUT.mkdir(parents=True, exist_ok=True)

    print(f"Reading: {PARQUET}")
    df = pd.read_parquet(PARQUET)

    print(f"Rows: {len(df)}")
    print(f"Columns: {list(df.columns)}")

    sample = df.head(COUNT)

    for index, row in sample.iterrows():
        image = row["image"]

        if isinstance(image, dict):
            image_bytes = image["bytes"]
        else:
            image_bytes = image

        filename = OUT / f"{index + 1:03d}.jpg"
        filename.write_bytes(image_bytes)

    print(f"Extracted: {len(sample)} images")
    print(f"Output: {OUT}")


if __name__ == "__main__":
    main()