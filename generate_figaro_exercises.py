from pathlib import Path
import json
import random
from io import BytesIO

import pandas as pd
from PIL import Image


# ============================================================
# Paths
# ============================================================

ROOT = Path(__file__).resolve().parent

PARQUET = (
    ROOT
    / "datasets"
    / "figaro1k"
    / "data"
    / "train-00000-of-00001.parquet"
)

IMAGE_DIR = (
    ROOT
    / "web"
    / "content"
    / "images"
    / "figaro"
)

COURSE_DIR = (
    ROOT
    / "web"
    / "js"
    / "courses"
    / "figaro"
)

COURSE_FILE = COURSE_DIR / "index.js"


# ============================================================
# Settings
# ============================================================

CLASS_COUNT = 50
AREA_COMPARISON_COUNT = 25
BOX_COMPARISON_COUNT = 25

SEED = 42


# ============================================================
# Figaro classes
# ============================================================

LABELS = {
    0: "straight",
    1: "wavy",
    2: "curly",
    3: "kinky",
    4: "braids",
    5: "dreadlocks",
    6: "short-men",
}

DISPLAY_LABELS = {
    "straight": "Прямые",
    "wavy": "Волнистые",
    "curly": "Кудрявые",
    "kinky": "Очень кудрявые",
    "braids": "Косы",
    "dreadlocks": "Дреды",
    "short-men": "Короткая мужская стрижка",
}


# ============================================================
# Image helpers
# ============================================================

def load_image(image_data):
    """
    Figaro parquet stores image as:

        {
            "bytes": ...,
            "path": "Frame00001.png"
        }

    Convert it to PIL RGB.
    """

    if isinstance(image_data, dict):
        raw_bytes = image_data.get("bytes")

        if raw_bytes is None:
            raise RuntimeError(
                "Image dictionary does not contain 'bytes'"
            )

        image = Image.open(
            BytesIO(raw_bytes)
        )

    elif isinstance(image_data, Image.Image):
        image = image_data

    else:
        raise RuntimeError(
            f"Unsupported image type: {type(image_data)}"
        )

    return image.convert("RGB")


def load_mask(mask_data):
    """
    Figaro mask:

        0   = background
        255 = hair

    Returns a grayscale PIL image.
    """

    if isinstance(mask_data, dict):
        raw_bytes = mask_data.get("bytes")

        if raw_bytes is None:
            raise RuntimeError(
                "Mask dictionary does not contain 'bytes'"
            )

        mask = Image.open(
            BytesIO(raw_bytes)
        )

    elif isinstance(mask_data, Image.Image):
        mask = mask_data

    else:
        raise RuntimeError(
            f"Unsupported mask type: {type(mask_data)}"
        )

    return mask.convert("L")


# ============================================================
# Mask analysis
# ============================================================

def analyze_mask(mask):
    """
    Extract objective geometric properties from the
    pixel-level hair mask.
    """

    width, height = mask.size

    pixels = list(mask.getdata())

    hair_pixels = sum(
        1 for value in pixels
        if value > 0
    )

    total_pixels = width * height

    coverage = (
        hair_pixels / total_pixels
        if total_pixels
        else 0
    )

    # Find bounding box of hair.
    bbox = mask.getbbox()

    if bbox is None:
        bbox_width = 0
        bbox_height = 0
        bbox_area = 0
        bbox_left = 0
        bbox_top = 0
        bbox_right = 0
        bbox_bottom = 0
    else:
        (
            bbox_left,
            bbox_top,
            bbox_right,
            bbox_bottom,
        ) = bbox

        bbox_width = bbox_right - bbox_left
        bbox_height = bbox_bottom - bbox_top
        bbox_area = bbox_width * bbox_height

    width_ratio = (
        bbox_width / width
        if width
        else 0
    )

    height_ratio = (
        bbox_height / height
        if height
        else 0
    )

    return {
        "image_width": width,
        "image_height": height,
        "hair_pixels": hair_pixels,
        "coverage": coverage,
        "bbox_width": bbox_width,
        "bbox_height": bbox_height,
        "bbox_area": bbox_area,
        "width_ratio": width_ratio,
        "height_ratio": height_ratio,
    }


# ============================================================
# Dataset preparation
# ============================================================

def prepare_records(df):
    """
    Read all rows and calculate mask features once.
    """

    records = []

    for index, row in df.iterrows():

        class_id = int(
            row["hairstyle"]
        )

        if class_id not in LABELS:
            raise RuntimeError(
                f"Unknown hairstyle class id: {class_id}"
            )

        image = load_image(
            row["image"]
        )

        mask = load_mask(
            row["mask"]
        )

        if image.size != mask.size:
            raise RuntimeError(
                "Image/mask size mismatch "
                f"at frame {row['frame']}: "
                f"image={image.size}, "
                f"mask={mask.size}"
            )

        features = analyze_mask(mask)

        records.append(
            {
                "source_index": int(index),
                "frame": int(row["frame"]),
                "class_id": class_id,
                "label": LABELS[class_id],
                "image": image,
                "mask": mask,
                "features": features,
            }
        )

    return records


# ============================================================
# Image export
# ============================================================

def save_image(record, image_number):
    """
    Save original image into the SisFlow web assets.
    """

    image_path = (
        IMAGE_DIR
        / f"{image_number:03d}.jpg"
    )

    record["image"].save(
        image_path,
        format="JPEG",
        quality=92,
    )

    return image_path


# ============================================================
# Class recognition
# ============================================================

def make_class_options(
    correct_label,
    all_labels,
):
    distractors = [
        label
        for label in all_labels
        if label != correct_label
    ]

    random.shuffle(distractors)

    options = [
        correct_label,
        *distractors[:3],
    ]

    random.shuffle(options)

    return options


def build_class_screen(
    screen_id,
    image_number,
    record,
    all_labels,
):
    label = record["label"]

    options = make_class_options(
        correct_label=label,
        all_labels=all_labels,
    )

    option_objects = []

    for option in options:
        option_objects.append(
            {
                "text": DISPLAY_LABELS[option],
                "correct": option == label,
            }
        )

    return {
        "id": screen_id,
        "type": "media-quiz",

        "data": {
            "eyebrow": "РАСПОЗНАВАНИЕ",

            "title": "Определи тип волос",

            "lead": (
                "Посмотри на изображение и выбери "
                "наиболее подходящее описание."
            ),

            "image": (
                f"/content/images/figaro/"
                f"{image_number:03d}.jpg"
            ),

            "imageAlt": "Фотография волос",

            "question": (
                "Какой класс волос представлен "
                "на фотографии?"
            ),

            "options": option_objects,

            "feedback": {
                "correct": (
                    f"Верно. Это категория "
                    f"«{DISPLAY_LABELS[label]}»."
                ),

                "retry": (
                    "Посмотри ещё раз. Сравни форму "
                    "и структуру волос с предложенными "
                    "вариантами."
                ),
            },
        },

        "source": {
            "dataset": "figaro1k",
            "frame": record["frame"],
            "original_class_id": record["class_id"],
            "original_label": label,
            "mask_coverage": record["features"]["coverage"],
        },
    }


# ============================================================
# Area comparison
# ============================================================

def build_area_comparison(
    screen_id,
    image_a_number,
    image_b_number,
    record_a,
    record_b,
):
    coverage_a = record_a["features"]["coverage"]
    coverage_b = record_b["features"]["coverage"]

    # Equal values are skipped by caller.
    correct_index = (
        0 if coverage_a > coverage_b else 1
    )

    return {
        "id": screen_id,
        "type": "pair-quiz",

        "data": {
            "eyebrow": "СРАВНЕНИЕ ПО МАСКЕ",

            "title": "Где волос занимает большую площадь?",

            "lead": (
                "Посмотри на оба изображения и выбери "
                "образец, где область волос занимает "
                "большую долю изображения."
            ),

            "options": [
                {
                    "label": "Образец A",
                    "image": (
                        f"/content/images/figaro/"
                        f"{image_a_number:03d}.jpg"
                    ),
                    "alt": "Образец A",
                    "correct": correct_index == 0,
                },
                {
                    "label": "Образец B",
                    "image": (
                        f"/content/images/figaro/"
                        f"{image_b_number:03d}.jpg"
                    ),
                    "alt": "Образец B",
                    "correct": correct_index == 1,
                },
            ],

            "feedback": {
                "correct": (
                    "Верно. Здесь сравнивается не название "
                    "причёски, а площадь области волос."
                ),

                "retry": (
                    "Попробуй ещё раз. Сравни, какую часть "
                    "кадра занимает область волос."
                ),
            },
        },

        "source": {
            "dataset": "figaro1k",
            "feature": "mask_coverage",
            "value_a": coverage_a,
            "value_b": coverage_b,
            "frame_a": record_a["frame"],
            "frame_b": record_b["frame"],
        },
    }


# ============================================================
# Bounding-box comparison
# ============================================================

def build_box_comparison(
    screen_id,
    image_a_number,
    image_b_number,
    record_a,
    record_b,
):
    height_a = record_a["features"]["height_ratio"]
    height_b = record_b["features"]["height_ratio"]

    correct_index = (
        0 if height_a > height_b else 1
    )

    return {
        "id": screen_id,
        "type": "pair-quiz",

        "data": {
            "eyebrow": "СРАВНЕНИЕ ПО ФОРМЕ",

            "title": "Где область волос выше?",

            "lead": (
                "Сравни два изображения и выбери "
                "образец, где область волос занимает "
                "большую долю высоты изображения."
            ),

            "options": [
                {
                    "label": "Образец A",
                    "image": (
                        f"/content/images/figaro/"
                        f"{image_a_number:03d}.jpg"
                    ),
                    "alt": "Образец A",
                    "correct": correct_index == 0,
                },
                {
                    "label": "Образец B",
                    "image": (
                        f"/content/images/figaro/"
                        f"{image_b_number:03d}.jpg"
                    ),
                    "alt": "Образец B",
                    "correct": correct_index == 1,
                },
            ],

            "feedback": {
                "correct": (
                    "Верно. Здесь используется геометрический "
                    "признак области волос."
                ),

                "retry": (
                    "Попробуй ещё раз. Сравни вертикальный "
                    "размер области волос на двух изображениях."
                ),
            },
        },

        "source": {
            "dataset": "figaro1k",
            "feature": "mask_height_ratio",
            "value_a": height_a,
            "value_b": height_b,
            "frame_a": record_a["frame"],
            "frame_b": record_b["frame"],
        },
    }


# ============================================================
# JS course writer
# ============================================================

def write_course(screens):
    COURSE_DIR.mkdir(
        parents=True,
        exist_ok=True,
    )

    course = {
        "id": "figaro",

        "ui": {
            "back": "← Назад",
            "next": "Дальше →",
            "start": "Начать →",
            "headerBrand": "SISFLOW",
        },

        "screens": screens,
    }

    content = (
        "export const figaroCourse = "
        + json.dumps(
            course,
            ensure_ascii=False,
            indent=4,
        )
        + ";\n"
    )

    COURSE_FILE.write_text(
        content,
        encoding="utf-8",
    )


# ============================================================
# Main
# ============================================================

def main():

    random.seed(SEED)

    print(
        f"Reading dataset: {PARQUET}"
    )

    if not PARQUET.exists():
        raise RuntimeError(
            f"Dataset file not found: {PARQUET}"
        )

    df = pd.read_parquet(
        PARQUET
    )

    print(
        f"Dataset rows: {len(df)}"
    )

    required_columns = {
        "image",
        "mask",
        "frame",
        "hairstyle",
    }

    missing = (
        required_columns
        - set(df.columns)
    )

    if missing:
        raise RuntimeError(
            "Missing columns: "
            + ", ".join(sorted(missing))
        )

    IMAGE_DIR.mkdir(
        parents=True,
        exist_ok=True,
    )

    # --------------------------------------------------------
    # Prepare records
    # --------------------------------------------------------

    print()
    print("Analyzing images and masks...")

    records = prepare_records(df)

    print(
        f"Analyzed records: {len(records)}"
    )

    # --------------------------------------------------------
    # Balanced class sample
    # --------------------------------------------------------

    by_class = {}

    for record in records:
        by_class.setdefault(
            record["class_id"],
            [],
        ).append(record)

    classes = sorted(
        by_class.keys()
    )

    per_class = CLASS_COUNT // len(classes)

    class_records = []

    for class_id in classes:

        candidates = by_class[class_id]

        random.shuffle(candidates)

        class_records.extend(
            candidates[:per_class]
        )

    random.shuffle(
        class_records
    )

    # --------------------------------------------------------
    # Save class-recognition images
    # --------------------------------------------------------

    screens = []

    image_number = 1

    all_labels = list(
        LABELS.values()
    )

    record_to_number = {}

    for record in class_records:

        save_image(
            record,
            image_number,
        )

        record_to_number[
            id(record)
        ] = image_number

        screen = build_class_screen(
            screen_id=100 + image_number,
            image_number=image_number,
            record=record,
            all_labels=all_labels,
        )

        screens.append(
            screen
        )

        image_number += 1

    # --------------------------------------------------------
    # Area comparison pairs
    # --------------------------------------------------------

    area_candidates = [
        record
        for record in records
        if record["features"]["coverage"] > 0
    ]

    random.shuffle(
        area_candidates
    )

    area_pairs = []

    attempts = 0

    while (
        len(area_pairs) < AREA_COMPARISON_COUNT
        and attempts < 10000
    ):
        attempts += 1

        a, b = random.sample(
            area_candidates,
            2,
        )

        va = a["features"]["coverage"]
        vb = b["features"]["coverage"]

        # Avoid nearly identical comparisons.
        if abs(va - vb) < 0.03:
            continue

        area_pairs.append(
            (a, b)
        )

    for record_a, record_b in area_pairs:

        number_a = record_to_number.get(
            id(record_a)
        )

        if number_a is None:
            number_a = image_number
            save_image(
                record_a,
                number_a,
            )
            record_to_number[
                id(record_a)
            ] = number_a
            image_number += 1

        number_b = record_to_number.get(
            id(record_b)
        )

        if number_b is None:
            number_b = image_number
            save_image(
                record_b,
                number_b,
            )
            record_to_number[
                id(record_b)
            ] = number_b
            image_number += 1

        screen = build_area_comparison(
            screen_id=200 + len(screens),
            image_a_number=number_a,
            image_b_number=number_b,
            record_a=record_a,
            record_b=record_b,
        )

        screens.append(
            screen
        )

    # --------------------------------------------------------
    # Bounding-box comparisons
    # --------------------------------------------------------

    box_candidates = [
        record
        for record in records
        if record["features"]["height_ratio"] > 0
    ]

    random.shuffle(
        box_candidates
    )

    box_pairs = []

    attempts = 0

    while (
        len(box_pairs) < BOX_COMPARISON_COUNT
        and attempts < 10000
    ):
        attempts += 1

        a, b = random.sample(
            box_candidates,
            2,
        )

        va = a["features"]["height_ratio"]
        vb = b["features"]["height_ratio"]

        if abs(va - vb) < 0.08:
            continue

        box_pairs.append(
            (a, b)
        )

    for record_a, record_b in box_pairs:

        number_a = record_to_number.get(
            id(record_a)
        )

        if number_a is None:
            number_a = image_number
            save_image(
                record_a,
                number_a,
            )
            record_to_number[
                id(record_a)
            ] = number_a
            image_number += 1

        number_b = record_to_number.get(
            id(record_b)
        )

        if number_b is None:
            number_b = image_number
            save_image(
                record_b,
                number_b,
            )
            record_to_number[
                id(record_b)
            ] = number_b
            image_number += 1

        screen = build_box_comparison(
            screen_id=300 + len(screens),
            image_a_number=number_a,
            image_b_number=number_b,
            record_a=record_a,
            record_b=record_b,
        )

        screens.append(
            screen
        )

    # --------------------------------------------------------
    # Write course
    # --------------------------------------------------------

    write_course(
        screens
    )

    print()
    print("Done.")
    print(
        f"Course: {COURSE_FILE}"
    )
    print(
        f"Screens: {len(screens)}"
    )
    print(
        f"Images: {image_number - 1}"
    )
    print(
        f"Class recognition: {len(class_records)}"
    )
    print(
        f"Area comparisons: {len(area_pairs)}"
    )
    print(
        f"Height comparisons: {len(box_pairs)}"
    )


if __name__ == "__main__":
    main()