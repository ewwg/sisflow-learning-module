from pathlib import Path
from io import BytesIO
from collections import defaultdict

import numpy as np
import pandas as pd
from PIL import Image


ROOT = Path(__file__).resolve().parent

PARQUET = (
    ROOT
    / "datasets"
    / "figaro1k"
    / "data"
    / "train-00000-of-00001.parquet"
)


LABELS = {
    0: "straight",
    1: "wavy",
    2: "curly",
    3: "kinky",
    4: "braids",
    5: "dreadlocks",
    6: "short-men",
}


def load_mask(data):
    return Image.open(
        BytesIO(data["bytes"])
    ).convert("L")


def analyze_mask(mask):
    arr = np.asarray(mask)

    height, width = arr.shape

    hair = arr > 0

    hair_pixels = int(
        hair.sum()
    )

    total_pixels = width * height

    coverage = (
        hair_pixels / total_pixels
        if total_pixels
        else 0
    )

    if hair_pixels == 0:
        return {
            "coverage": 0,
            "width_ratio": 0,
            "height_ratio": 0,
            "box_ratio": 0,
            "density": 0,
            "center_x": 0,
            "center_y": 0,
        }

    ys, xs = np.where(hair)

    left = int(xs.min())
    right = int(xs.max()) + 1

    top = int(ys.min())
    bottom = int(ys.max()) + 1

    bbox_width = right - left
    bbox_height = bottom - top

    box_area = (
        bbox_width * bbox_height
    )

    width_ratio = (
        bbox_width / width
    )

    height_ratio = (
        bbox_height / height
    )

    box_ratio = (
        bbox_width / bbox_height
        if bbox_height
        else 0
    )

    density = (
        hair_pixels / box_area
        if box_area
        else 0
    )

    center_x = (
        float(xs.mean()) / width
    )

    center_y = (
        float(ys.mean()) / height
    )

    return {
        "coverage": coverage,
        "width_ratio": width_ratio,
        "height_ratio": height_ratio,
        "box_ratio": box_ratio,
        "density": density,
        "center_x": center_x,
        "center_y": center_y,
    }


def main():

    print("Reading dataset...")

    df = pd.read_parquet(
        PARQUET
    )

    print(
        f"Rows: {len(df)}"
    )

    print(
        "Analyzing masks..."
    )

    groups = defaultdict(list)

    for index, row in df.iterrows():

        class_id = int(
            row["hairstyle"]
        )

        mask = load_mask(
            row["mask"]
        )

        features = analyze_mask(
            mask
        )

        groups[class_id].append(
            features
        )

        if (index + 1) % 100 == 0:
            print(
                f"  processed: {index + 1}/{len(df)}"
            )

    print()
    print(
        "=" * 70
    )
    print(
        "RESULTS BY CLASS"
    )
    print(
        "=" * 70
    )

    feature_names = [
        "coverage",
        "width_ratio",
        "height_ratio",
        "box_ratio",
        "density",
        "center_x",
        "center_y",
    ]

    for class_id in sorted(groups):

        label = LABELS[class_id]

        rows = groups[class_id]

        print()
        print(
            f"{label} ({len(rows)} samples)"
        )

        print(
            "-" * 70
        )

        for feature in feature_names:

            values = np.array([
                row[feature]
                for row in rows
            ])

            print(
                f"{feature:14s} "
                f"min={values.min():.4f} "
                f"mean={values.mean():.4f} "
                f"max={values.max():.4f}"
            )

    print()
    print(
        "=" * 70
    )
    print(
        "AVAILABLE DERIVED FEATURES"
    )
    print(
        "=" * 70
    )

    print(
        """
coverage
    Доля изображения, занятая волосами.

width_ratio
    Доля ширины изображения,
    занимаемая областью волос.

height_ratio
    Доля высоты изображения,
    занимаемая областью волос.

box_ratio
    Отношение ширины области волос
    к её высоте.

density
    Плотность волос внутри bounding box.

center_x
    Горизонтальное положение
    центра области волос.

center_y
    Вертикальное положение
    центра области волос.
"""
    )


if __name__ == "__main__":
    main()