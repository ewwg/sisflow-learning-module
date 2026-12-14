#!/usr/bin/env python3
# -*- coding: utf-8 -*-

"""
SisFlow / Marqo Polyvore
Select First Learning Pack

Takes the existing:
    coverage-review/

and creates a small first-review pack from the most useful
fashion categories.

This script does NOT modify:
    normalized-items.jsonl
    coverage-review/
    original extracted images

It creates:
    coverage-review/first-learning-pack/

The goal is NOT to decide what can be taught automatically.

The goal is to reduce 299 categories to a manageable first visual review.

Priority dimensions:
    - tops
    - bottoms
    - skirts
    - dresses
    - outerwear
    - footwear
    - bags
    - accessories

Selection is based on:
    1. semantic usefulness for basic visual learning
    2. number of available images
    3. category specificity
    4. diversity of garment/object types

Usage
-----
From project root:

    python tools/select_first_learning_pack.py

Optional:

    python tools/select_first_learning_pack.py --count 20
    python tools/select_first_learning_pack.py --sample-size 30
    python tools/select_first_learning_pack.py --clean
"""

from __future__ import annotations

import argparse
import json
import math
import shutil
import sys
from collections import defaultdict
from pathlib import Path
from typing import Any, Dict, Iterable, List, Optional


# ---------------------------------------------------------------------------
# Paths
# ---------------------------------------------------------------------------

PROJECT_ROOT = Path(__file__).resolve().parents[1]

DEFAULT_REVIEW_DIR = (
    PROJECT_ROOT
    / "datasets"
    / "marqo-polyvore"
    / "extracted"
    / "shard-00000"
    / "coverage-review"
)

DEFAULT_OUTPUT_DIR = (
    DEFAULT_REVIEW_DIR
    / "first-learning-pack"
)


# ---------------------------------------------------------------------------
# Priority configuration
# ---------------------------------------------------------------------------

# Broad learning families.
#
# These are intentionally broad because the first pack should teach
# perception from obvious contrasts before introducing fine terminology.

FAMILY_RULES = {
    "tops": [
        "tops",
        "t-shirts",
        "tank tops",
        "blouses",
        "sweaters",
        "cardigans",
        "sweatshirts",
        "hoodies",
        "tunics",
        "shirts",
    ],

    "bottoms": [
        "pants",
        "jeans",
        "skinny jeans",
        "boyfriend jeans",
        "straight leg jeans",
        "bootcut jeans",
        "shorts",
        "leggings",
        "activewear pants",
        "capri & cropped pants",
    ],

    "skirts": [
        "skirts",
        "knee length skirts",
        "mini skirts",
        "long skirts",
        "maxi skirts",
    ],

    "dresses": [
        "day dresses",
        "cocktail dresses",
        "gowns",
        "dresses",
        "rompers",
        "jumpsuits",
    ],

    "outerwear": [
        "outerwear",
        "jackets",
        "blazers",
        "coats",
        "vests",
    ],

    "footwear": [
        "shoes",
        "pumps",
        "sandals",
        "sneakers",
        "boots",
        "ankle booties",
        "flats",
        "loafers & moccasins",
        "oxfords",
        "slippers",
        "flip flops",
        "knee high boots",
        "mid calf boots",
        "over-the-knee boots",
    ],

    "bags": [
        "bags",
        "handbags",
        "shoulder bags",
        "tote bags",
        "clutches",
        "backpacks",
        "messenger bags",
    ],

    "accessories": [
        "necklaces",
        "earrings",
        "bracelets & bangles",
        "rings",
        "jewelry",
        "brooches",
        "charms & pendants",
        "sunglasses",
        "eyeglasses",
        "hats",
        "scarves",
        "belts",
        "gloves",
        "tights",
        "socks",
        "watches",
        "hair accessories",
    ],
}


# Explicit preference for the first 20 categories.

# These are deliberately varied rather than simply the 20 largest
# categories. The point is to expose different visual structures.

PREFERRED_CATEGORIES = [
    # Tops
    "Tops",
    "T-Shirts",
    "Blouses",
    "Sweaters",

    # Bottoms
    "Pants",
    "Skinny Jeans",
    "Shorts",

    # Skirts
    "Knee Length Skirts",
    "Mini Skirts",
    "Long Skirts",

    # One-piece
    "Day Dresses",
    "Cocktail Dresses",

    # Outerwear
    "Jackets",
    "Blazers",
    "Coats",

    # Footwear
    "Pumps",
    "Sneakers",
    "Sandals",

    # Bags
    "Handbags",
    "Shoulder Bags",
]


# ---------------------------------------------------------------------------
# Helpers
# ---------------------------------------------------------------------------


def normalize(value: Any) -> str:
    if value is None:
        return ""

    return " ".join(str(value).strip().lower().split())


def slugify(value: str) -> str:
    value = normalize(value)

    replacements = {
        "&": "and",
        "/": " ",
        "\\": " ",
        "_": " ",
        "-": " ",
    }

    for old, new in replacements.items():
        value = value.replace(old, new)

    result = []

    for char in value:
        if char.isalnum():
            result.append(char)
        elif result and result[-1] != "-":
            result.append("-")

    slug = "".join(result).strip("-")

    while "--" in slug:
        slug = slug.replace("--", "-")

    return slug or "unknown"


def read_json(path: Path) -> Dict[str, Any]:
    with path.open("r", encoding="utf-8") as f:
        return json.load(f)


def write_json(path: Path, data: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)

    path.write_text(
        json.dumps(
            data,
            ensure_ascii=False,
            indent=2,
        ),
        encoding="utf-8",
    )


def read_jsonl(path: Path) -> Iterable[Dict[str, Any]]:
    with path.open("r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()

            if not line:
                continue

            try:
                value = json.loads(line)
            except json.JSONDecodeError:
                continue

            if isinstance(value, dict):
                yield value


def write_jsonl(path: Path, rows: Iterable[Dict[str, Any]]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)

    with path.open("w", encoding="utf-8") as f:
        for row in rows:
            f.write(
                json.dumps(
                    row,
                    ensure_ascii=False,
                    separators=(",", ":"),
                )
                + "\n"
            )


# ---------------------------------------------------------------------------
# Category family
# ---------------------------------------------------------------------------


def get_family(category: str) -> str:
    key = normalize(category)

    for family, categories in FAMILY_RULES.items():
        normalized_categories = {
            normalize(x)
            for x in categories
        }

        if key in normalized_categories:
            return family

    return "other"


def category_score(
    category: str,
    total: int,
) -> float:
    """
    Score is used only as a fallback.

    Explicit PREFERRED_CATEGORIES always take priority.
    """

    family = get_family(category)

    family_weight = {
        "tops": 10,
        "bottoms": 10,
        "skirts": 10,
        "dresses": 10,
        "outerwear": 9,
        "footwear": 8,
        "bags": 7,
        "accessories": 6,
        "other": 0,
    }.get(family, 0)

    # Enough images matters, but should not dominate diversity.
    volume_bonus = min(math.log2(max(total, 1)), 10)

    return family_weight * 100 + volume_bonus


# ---------------------------------------------------------------------------
# Contact sheet
# ---------------------------------------------------------------------------


def create_contact_sheet(
    image_paths: List[Path],
    output_path: Path,
    labels: Optional[List[str]] = None,
    columns: int = 5,
    thumb_width: int = 220,
    thumb_height: int = 220,
) -> bool:

    try:
        from PIL import Image, ImageDraw, ImageFont
    except ImportError:
        print(
            "[WARN] Pillow is not installed. "
            "Contact sheets will not be created."
        )
        return False

    if not image_paths:
        return False

    rows = math.ceil(
        len(image_paths) / columns
    )

    padding = 10
    label_height = 32

    cell_width = thumb_width + padding * 2

    cell_height = (
        thumb_height
        + label_height
        + padding * 2
    )

    sheet = Image.new(
        "RGB",
        (
            columns * cell_width,
            rows * cell_height,
        ),
        "white",
    )

    draw = ImageDraw.Draw(sheet)

    try:
        font = ImageFont.truetype(
            "arial.ttf",
            13,
        )
    except Exception:
        font = ImageFont.load_default()

    used = 0

    for index, image_path in enumerate(image_paths):

        try:
            with Image.open(image_path) as source:
                image = source.convert("RGB")

                image.thumbnail(
                    (
                        thumb_width,
                        thumb_height,
                    )
                )

                canvas = Image.new(
                    "RGB",
                    (
                        thumb_width,
                        thumb_height,
                    ),
                    "white",
                )

                x_offset = (
                    thumb_width - image.width
                ) // 2

                y_offset = (
                    thumb_height - image.height
                ) // 2

                canvas.paste(
                    image,
                    (
                        x_offset,
                        y_offset,
                    ),
                )

        except Exception:
            continue

        row = index // columns
        col = index % columns

        x = (
            col * cell_width
            + padding
        )

        y = (
            row * cell_height
            + padding
        )

        sheet.paste(
            canvas,
            (
                x,
                y,
            ),
        )

        if labels and index < len(labels):
            label = labels[index]
        else:
            label = image_path.stem

        draw.text(
            (
                x,
                y + thumb_height + 5,
            ),
            label[:30],
            fill="black",
            font=font,
        )

        used += 1

    output_path.parent.mkdir(
        parents=True,
        exist_ok=True,
    )

    sheet.save(
        output_path,
        quality=92,
    )

    return used > 0


# ---------------------------------------------------------------------------
# Load existing coverage review
# ---------------------------------------------------------------------------


def load_categories(
    review_dir: Path,
) -> Dict[str, Dict[str, Any]]:
    categories_path = (
        review_dir
        / "categories.json"
    )

    if not categories_path.exists():
        raise FileNotFoundError(
            f"Missing:\n{categories_path}\n\n"
            "Run analyze_marqo_learning_coverage.py first."
        )

    return read_json(categories_path)


def find_category_items(
    review_dir: Path,
    category_slug: str,
) -> List[Dict[str, Any]]:

    category_dir = (
        review_dir
        / category_slug
    )

    items_path = (
        category_dir
        / "items.jsonl"
    )

    if not items_path.exists():
        return []

    return list(
        read_jsonl(items_path)
    )


# ---------------------------------------------------------------------------
# Selection
# ---------------------------------------------------------------------------


def select_categories(
    categories: Dict[str, Dict[str, Any]],
    count: int,
) -> List[Dict[str, Any]]:

    by_normalized = {
        normalize(name): {
            "name": name,
            **data,
        }
        for name, data in categories.items()
    }

    selected: List[Dict[str, Any]] = []
    selected_names = set()

    # ---------------------------------------------------------------
    # 1. Preferred categories
    # ---------------------------------------------------------------

    for preferred in PREFERRED_CATEGORIES:

        key = normalize(preferred)

        if key not in by_normalized:
            continue

        entry = by_normalized[key]

        if entry["name"] in selected_names:
            continue

        selected.append(
            {
                "category": entry["name"],
                "family": get_family(
                    entry["name"]
                ),
                "total": int(
                    entry.get(
                        "total",
                        0,
                    )
                ),
                "selection_reason":
                    "preferred_first_pack",
            }
        )

        selected_names.add(
            entry["name"]
        )

        if len(selected) >= count:
            return selected

    # ---------------------------------------------------------------
    # 2. Fill remaining slots by family diversity
    # ---------------------------------------------------------------

    candidates = []

    for name, data in categories.items():

        if name in selected_names:
            continue

        total = int(
            data.get(
                "total",
                0,
            )
        )

        family = get_family(name)

        candidates.append(
            {
                "category": name,
                "family": family,
                "total": total,
                "score": category_score(
                    name,
                    total,
                ),
                "selection_reason":
                    "family_and_volume",
            }
        )

    candidates.sort(
        key=lambda x: (
            x["score"],
            x["total"],
        ),
        reverse=True,
    )

    family_counts = defaultdict(int)

    for item in selected:
        family_counts[
            item["family"]
        ] += 1

    for candidate in candidates:

        if len(selected) >= count:
            break

        family = candidate["family"]

        # Prevent one family from consuming the whole pack.
        if family != "other" and family_counts[family] >= 5:
            continue

        selected.append(
            candidate
        )

        selected_names.add(
            candidate["category"]
        )

        family_counts[family] += 1

    # ---------------------------------------------------------------
    # 3. Final fallback
    # ---------------------------------------------------------------

    if len(selected) < count:

        for candidate in candidates:

            if len(selected) >= count:
                break

            if candidate["category"] in selected_names:
                continue

            selected.append(
                candidate
            )

            selected_names.add(
                candidate["category"]
            )

    return selected[:count]


# ---------------------------------------------------------------------------
# Copy category
# ---------------------------------------------------------------------------


def copy_category(
    review_dir: Path,
    output_dir: Path,
    category: str,
    sample_size: int,
) -> Dict[str, Any]:

    category_slug = slugify(category)

    source_dir = (
        review_dir
        / category_slug
    )

    source_items_path = (
        source_dir
        / "items.jsonl"
    )

    if not source_items_path.exists():
        return {
            "category": category,
            "slug": category_slug,
            "status": "missing",
            "selected": 0,
        }

    items = list(
        read_jsonl(
            source_items_path
        )
    )

    items = items[:sample_size]

    destination_dir = (
        output_dir
        / category_slug
    )

    destination_images = (
        destination_dir
        / "images"
    )

    destination_images.mkdir(
        parents=True,
        exist_ok=True,
    )

    copied_items = []

    for item in items:

        source_image = item.get(
            "review_image"
        )

        if not source_image:
            source_image = item.get(
                "image_path"
            )

        if not source_image:
            continue

        source_path = Path(
            source_image
        )

        if not source_path.exists():
            continue

        destination_path = (
            destination_images
            / source_path.name
        )

        try:
            shutil.copy2(
                source_path,
                destination_path,
            )
        except OSError as exc:
            print(
                f"[WARN] Could not copy "
                f"{source_path}: {exc}",
                file=sys.stderr,
            )
            continue

        copied_item = dict(item)

        copied_item[
            "learning_pack_image"
        ] = str(
            destination_path
        )

        copied_items.append(
            copied_item
        )

    write_jsonl(
        destination_dir
        / "items.jsonl",
        copied_items,
    )

    # Contact sheet.
    image_paths = [
        Path(
            item["learning_pack_image"]
        )
        for item in copied_items
    ]

    labels = [
        str(
            item.get(
                "item_id",
                path.stem,
            )
        )
        for item, path in zip(
            copied_items,
            image_paths,
        )
    ]

    sheet_created = create_contact_sheet(
        image_paths=image_paths,
        output_path=(
            destination_dir
            / "contact-sheet.jpg"
        ),
        labels=labels,
    )

    return {
        "category": category,
        "slug": category_slug,
        "status": "ok",
        "selected": len(items),
        "copied": len(copied_items),
        "contact_sheet": sheet_created,
    }


# ---------------------------------------------------------------------------
# CLI
# ---------------------------------------------------------------------------


def parse_args() -> argparse.Namespace:

    parser = argparse.ArgumentParser(
        description=(
            "Select a compact first SisFlow "
            "learning-review pack from "
            "the existing Marqo coverage review."
        )
    )

    parser.add_argument(
        "--review-dir",
        type=Path,
        default=DEFAULT_REVIEW_DIR,
        help="Existing coverage-review directory",
    )

    parser.add_argument(
        "--output",
        type=Path,
        default=DEFAULT_OUTPUT_DIR,
        help="First learning pack output directory",
    )

    parser.add_argument(
        "--count",
        type=int,
        default=20,
        help="Number of categories to select",
    )

    parser.add_argument(
        "--sample-size",
        type=int,
        default=50,
        help=(
            "Maximum images copied per category "
            "(default: 50)"
        ),
    )

    parser.add_argument(
        "--clean",
        action="store_true",
        help="Remove existing first-learning-pack first",
    )

    return parser.parse_args()


# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------


def main() -> int:

    args = parse_args()

    review_dir = (
        args.review_dir
        .resolve()
    )

    output_dir = (
        args.output
        .resolve()
    )

    print("=" * 70)
    print(
        "SISFLOW / MARQO "
        "FIRST LEARNING PACK SELECTOR"
    )
    print("=" * 70)

    print(
        f"Review directory:\n"
        f"  {review_dir}"
    )

    print(
        f"Output directory:\n"
        f"  {output_dir}"
    )

    print(
        f"Requested categories: "
        f"{args.count}"
    )

    print(
        f"Images per category: "
        f"{args.sample_size}"
    )

    print("")

    if not review_dir.exists():
        print(
            "[ERROR] coverage-review does not exist:\n"
            f"{review_dir}",
            file=sys.stderr,
        )

        print(
            "\nRun first:\n"
            "python tools\\analyze_marqo_learning_coverage.py "
            "--clean",
            file=sys.stderr,
        )

        return 1

    if args.count < 1:
        print(
            "[ERROR] --count must be >= 1",
            file=sys.stderr,
        )
        return 2

    if args.sample_size < 1:
        print(
            "[ERROR] --sample-size must be >= 1",
            file=sys.stderr,
        )
        return 2

    # ---------------------------------------------------------------
    # Clean
    # ---------------------------------------------------------------

    if args.clean and output_dir.exists():
        print(
            f"[CLEAN] Removing:\n"
            f"  {output_dir}"
        )

        shutil.rmtree(
            output_dir
        )

    output_dir.mkdir(
        parents=True,
        exist_ok=True,
    )

    # ---------------------------------------------------------------
    # Load
    # ---------------------------------------------------------------

    print(
        "[1/4] Loading category report ..."
    )

    try:
        categories = load_categories(
            review_dir
        )
    except FileNotFoundError as exc:
        print(
            f"[ERROR] {exc}",
            file=sys.stderr,
        )
        return 1

    print(
        f"      categories available: "
        f"{len(categories)}"
    )

    # ---------------------------------------------------------------
    # Select
    # ---------------------------------------------------------------

    print(
        "[2/4] Selecting first-pack categories ..."
    )

    selected = select_categories(
        categories,
        args.count,
    )

    if not selected:
        print(
            "[ERROR] No categories selected.",
            file=sys.stderr,
        )
        return 1

    for index, item in enumerate(
        selected,
        1,
    ):
        print(
            f"      {index:02d}. "
            f"{item['category']} "
            f"[{item['family']}] "
            f"({item['total']})"
        )

    # ---------------------------------------------------------------
    # Copy
    # ---------------------------------------------------------------

    print(
        "\n[3/4] Building first-learning-pack ..."
    )

    results = []

    for item in selected:

        result = copy_category(
            review_dir=review_dir,
            output_dir=output_dir,
            category=item["category"],
            sample_size=args.sample_size,
        )

        result[
            "family"
        ] = item["family"]

        result[
            "total_available"
        ] = item["total"]

        result[
            "selection_reason"
        ] = item["selection_reason"]

        results.append(
            result
        )

    # ---------------------------------------------------------------
    # Reports
    # ---------------------------------------------------------------

    print(
        "[4/4] Writing reports ..."
    )

    family_counts = defaultdict(int)

    total_available = 0
    total_selected = 0
    total_copied = 0

    for item in results:

        family_counts[
            item["family"]
        ] += 1

        total_available += int(
            item.get(
                "total_available",
                0,
            )
        )

        total_selected += int(
            item.get(
                "selected",
                0,
            )
        )

        total_copied += int(
            item.get(
                "copied",
                0,
            )
        )

    report = {
        "schema_version": "1.0",
        "purpose": (
            "Compact visual review pack for "
            "the first SisFlow learning-coverage pass."
        ),
        "source": str(
            review_dir
        ),
        "output": str(
            output_dir
        ),
        "selection": {
            "requested_categories": args.count,
            "sample_size_per_category": args.sample_size,
        },
        "summary": {
            "categories_selected": len(
                results
            ),
            "total_available_images": total_available,
            "images_selected": total_selected,
            "images_copied": total_copied,
        },
        "families": dict(
            family_counts
        ),
        "categories": results,

        "learning_operations_to_review": [
            "category",
            "silhouette",
            "length",
            "color",
            "pattern",
        ],

        "important_note": (
            "This pack does not establish that an operation "
            "is learnable. It only provides representative "
            "visual material for manual coverage review."
        ),
    }

    write_json(
        output_dir
        / "report.json",
        report,
    )

    # ---------------------------------------------------------------
    # Selected-items.jsonl
    # ---------------------------------------------------------------

    all_items = []

    for result in results:

        category_dir = (
            output_dir
            / result["slug"]
        )

        items_path = (
            category_dir
            / "items.jsonl"
        )

        if items_path.exists():
            all_items.extend(
                read_jsonl(
                    items_path
                )
            )

    write_jsonl(
        output_dir
        / "selected-items.jsonl",
        all_items,
    )

    # ---------------------------------------------------------------
    # Human-readable report
    # ---------------------------------------------------------------

    lines = []

    lines.append(
        "SISFLOW / MARQO "
        "FIRST LEARNING PACK"
    )

    lines.append(
        "=" * 60
    )

    lines.append("")

    lines.append(
        f"Categories selected: "
        f"{len(results)}"
    )

    lines.append(
        f"Images selected: "
        f"{total_selected}"
    )

    lines.append(
        f"Images copied: "
        f"{total_copied}"
    )

    lines.append("")

    lines.append(
        "Learning families:"
    )

    for family in sorted(
        family_counts
    ):
        lines.append(
            f"  {family}: "
            f"{family_counts[family]}"
        )

    lines.append("")

    lines.append(
        "Selected categories:"
    )

    for index, result in enumerate(
        results,
        1,
    ):
        lines.append(
            f"  {index:02d}. "
            f"{result['category']} "
            f"[{result['family']}] "
            f"- "
            f"{result['copied']} images"
        )

    lines.append("")

    lines.append(
        "First visual operations to inspect:"
    )

    lines.append(
        "  1. category"
    )

    lines.append(
        "  2. silhouette"
    )

    lines.append(
        "  3. length"
    )

    lines.append(
        "  4. color"
    )

    lines.append(
        "  5. pattern"
    )

    lines.append("")

    lines.append(
        "IMPORTANT:"
    )

    lines.append(
        "The presence of a category does not prove "
        "that a learning operation is visually usable."
    )

    lines.append(
        "Use the contact sheets for actual visual review."
    )

    (output_dir / "report.txt").write_text(
        "\n".join(lines) + "\n",
        encoding="utf-8",
    )

    # ---------------------------------------------------------------
    # Final
    # ---------------------------------------------------------------

    print("")
    print("=" * 70)
    print("DONE")
    print("=" * 70)

    print(
        f"Categories selected: "
        f"{len(results)}"
    )

    print(
        f"Images selected: "
        f"{total_selected}"
    )

    print(
        f"Images copied: "
        f"{total_copied}"
    )

    print("")
    print(
        "Output:"
    )

    print(
        f"  {output_dir}"
    )

    print("")
    print(
        "Important:"
    )

    print(
        f"  {output_dir / 'report.txt'}"
    )

    print(
        f"  {output_dir / 'report.json'}"
    )

    print(
        f"  {output_dir / 'selected-items.jsonl'}"
    )

    print("")
    print(
        "Open the contact-sheet.jpg files inside "
        "first-learning-pack."
    )

    return 0


if __name__ == "__main__":
    raise SystemExit(
        main()
    )