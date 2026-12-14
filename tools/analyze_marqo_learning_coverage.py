#!/usr/bin/env python3
# -*- coding: utf-8 -*-

"""
SisFlow / Marqo Polyvore
Learning Coverage Analyzer

Purpose
-------
Prepare a visual review pack for the first learning-coverage pass.

The script DOES NOT attempt to infer:
    - silhouette
    - length
    - color
    - pattern

from the metadata.

Instead it:
    1. Reads normalized-items.jsonl.
    2. Groups items by normalized domain/type/category.
    3. Selects representative images.
    4. Creates review folders.
    5. Creates contact sheets.
    6. Writes metadata for every selected image.
    7. Produces a coverage-review report that can later be filled
       manually after visual inspection.

Initial learning operations:
    - category
    - silhouette
    - length
    - color
    - pattern

Expected input
--------------
C:\\Go\\sisflow-learning-module-v2\\datasets\\marqo-polyvore\\
extracted\\shard-00000\\normalized-items.jsonl

Expected image directory
------------------------
C:\\Go\\sisflow-learning-module-v2\\datasets\\marqo-polyvore\\
extracted\\shard-00000\\images

Output
------
...\\coverage-review\\
    report.json
    report.txt
    selected-items.jsonl
    categories.json
    review-manifest.jsonl
    <category>\\
        contact-sheet.jpg
        items.jsonl
        images\\
            ...

Usage
-----
python tools/analyze_marqo_learning_coverage.py

Optional:
python tools/analyze_marqo_learning_coverage.py --sample-size 50
python tools/analyze_marqo_learning_coverage.py --sheet-cols 5
python tools/analyze_marqo_learning_coverage.py --seed 42
python tools/analyze_marqo_learning_coverage.py --domain fashion
python tools/analyze_marqo_learning_coverage.py --category "Day Dresses"
python tools/analyze_marqo_learning_coverage.py --all-categories
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import random
import re
import shutil
import sys
from collections import Counter, defaultdict
from pathlib import Path
from typing import Any, Dict, Iterable, List, Optional, Tuple


# ---------------------------------------------------------------------------
# Configuration
# ---------------------------------------------------------------------------

PROJECT_ROOT = Path(__file__).resolve().parents[1]

DEFAULT_INPUT = (
    PROJECT_ROOT
    / "datasets"
    / "marqo-polyvore"
    / "extracted"
    / "shard-00000"
    / "normalized-items.jsonl"
)

DEFAULT_IMAGE_DIR = (
    PROJECT_ROOT
    / "datasets"
    / "marqo-polyvore"
    / "extracted"
    / "shard-00000"
    / "images"
)

DEFAULT_OUTPUT = (
    PROJECT_ROOT
    / "datasets"
    / "marqo-polyvore"
    / "extracted"
    / "shard-00000"
    / "coverage-review"
)

DEFAULT_SAMPLE_SIZE = 50
DEFAULT_SHEET_COLS = 5
DEFAULT_THUMB_WIDTH = 220
DEFAULT_THUMB_HEIGHT = 220
DEFAULT_SHEET_PADDING = 10

LEARNING_OPERATIONS = [
    "category",
    "silhouette",
    "length",
    "color",
    "pattern",
]


# ---------------------------------------------------------------------------
# Optional PIL
# ---------------------------------------------------------------------------

try:
    from PIL import Image, ImageDraw, ImageFont

    PIL_AVAILABLE = True
except ImportError:
    PIL_AVAILABLE = False


# ---------------------------------------------------------------------------
# Generic helpers
# ---------------------------------------------------------------------------


def normalize_text(value: Any) -> str:
    if value is None:
        return ""

    text = str(value).strip()
    text = re.sub(r"\s+", " ", text)
    return text


def slugify(value: str, fallback: str = "unknown") -> str:
    value = normalize_text(value).lower()

    value = value.replace("&", " and ")
    value = value.replace("/", " ")
    value = value.replace("\\", " ")

    value = re.sub(r"[^a-z0-9]+", "-", value)
    value = re.sub(r"-+", "-", value)
    value = value.strip("-")

    return value or fallback


def stable_hash(value: str) -> str:
    return hashlib.sha1(value.encode("utf-8")).hexdigest()[:10]


def safe_int(value: Any, default: int = 0) -> int:
    try:
        return int(value)
    except (TypeError, ValueError):
        return default


def get_first(item: Dict[str, Any], keys: Iterable[str], default: Any = None) -> Any:
    for key in keys:
        if key in item and item[key] not in (None, ""):
            return item[key]
    return default


def ensure_dir(path: Path) -> None:
    path.mkdir(parents=True, exist_ok=True)


def json_dump(path: Path, data: Any) -> None:
    path.write_text(
        json.dumps(
            data,
            ensure_ascii=False,
            indent=2,
        ),
        encoding="utf-8",
    )


def jsonl_write(path: Path, rows: Iterable[Dict[str, Any]]) -> None:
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


def read_jsonl(path: Path) -> Iterable[Dict[str, Any]]:
    with path.open("r", encoding="utf-8") as f:
        for line_number, line in enumerate(f, 1):
            line = line.strip()

            if not line:
                continue

            try:
                data = json.loads(line)
            except json.JSONDecodeError as exc:
                print(
                    f"[WARN] Invalid JSON at line {line_number}: {exc}",
                    file=sys.stderr,
                )
                continue

            if isinstance(data, dict):
                yield data


# ---------------------------------------------------------------------------
# Metadata extraction
# ---------------------------------------------------------------------------


def extract_item_id(item: Dict[str, Any], fallback_index: int) -> str:
    value = get_first(
        item,
        [
            "item_ID",
            "item_id",
            "itemId",
            "id",
            "image_id",
        ],
    )

    if value:
        return normalize_text(value)

    return f"item-{fallback_index:06d}"


def extract_image_name(item: Dict[str, Any]) -> str:
    value = get_first(
        item,
        [
            "image",
            "image_path",
            "image_file",
            "file_name",
            "filename",
        ],
    )

    if isinstance(value, dict):
        value = get_first(
            value,
            [
                "path",
                "file_name",
                "filename",
                "name",
            ],
        )

    if not value:
        return ""

    return normalize_text(value)


def extract_original_category(item: Dict[str, Any]) -> str:
    value = get_first(
        item,
        [
            "category_original",
            "category",
            "original_category",
            "semantic_category",
        ],
    )

    return normalize_text(value)


def extract_normalized_category(item: Dict[str, Any]) -> str:
    value = get_first(
        item,
        [
            "category_normalized",
            "normalized_category",
            "type",
        ],
    )

    return normalize_text(value)


def extract_domain(item: Dict[str, Any]) -> str:
    return normalize_text(
        get_first(
            item,
            [
                "domain",
                "normalized_domain",
            ],
            "unknown",
        )
    ).lower()


def extract_aspect(item: Dict[str, Any]) -> str:
    return normalize_text(
        get_first(
            item,
            [
                "aspect",
                "normalized_aspect",
            ],
            "",
        )
    ).lower()


def extract_type(item: Dict[str, Any]) -> str:
    return normalize_text(
        get_first(
            item,
            [
                "type",
                "normalized_type",
            ],
            "",
        )
    ).lower()


def extract_outfit_role(item: Dict[str, Any]) -> str:
    return normalize_text(
        get_first(
            item,
            [
                "outfit_role",
                "role",
            ],
            "",
        )
    ).lower()


def build_record(item: Dict[str, Any], index: int) -> Dict[str, Any]:
    item_id = extract_item_id(item, index)
    image_name = extract_image_name(item)

    return {
        "item_id": item_id,
        "image_name": image_name,
        "category_original": extract_original_category(item),
        "category_normalized": extract_normalized_category(item),
        "domain": extract_domain(item),
        "aspect": extract_aspect(item),
        "type": extract_type(item),
        "outfit_role": extract_outfit_role(item),
        "source_metadata": item,
    }


# ---------------------------------------------------------------------------
# Category filtering
# ---------------------------------------------------------------------------


def category_key(record: Dict[str, Any]) -> str:
    value = (
        record.get("category_normalized")
        or record.get("category_original")
        or record.get("type")
        or "unknown"
    )

    return normalize_text(value)


def is_reviewable_domain(domain: str) -> bool:
    """
    The first learning-coverage pass is primarily intended for fashion.

    Beauty/environment are allowed if explicitly requested with --domain.
    Unknown is allowed so the user can inspect classification quality.
    """
    return domain in {
        "fashion",
        "beauty",
        "environment",
        "unknown",
        "non_wearable",
    }


def record_matches_domain(record: Dict[str, Any], domain: Optional[str]) -> bool:
    if not domain:
        return True

    return record.get("domain", "unknown").lower() == domain.lower()


def record_matches_category(
    record: Dict[str, Any],
    category: Optional[str],
) -> bool:
    if not category:
        return True

    wanted = normalize_text(category).lower()

    candidates = [
        normalize_text(record.get("category_normalized", "")).lower(),
        normalize_text(record.get("category_original", "")).lower(),
        normalize_text(record.get("type", "")).lower(),
    ]

    return wanted in candidates


# ---------------------------------------------------------------------------
# Image resolution
# ---------------------------------------------------------------------------


def possible_image_paths(image_dir: Path, image_name: str) -> List[Path]:
    if not image_name:
        return []

    raw = Path(image_name)

    candidates = []

    if raw.is_absolute():
        candidates.append(raw)

    candidates.append(image_dir / raw)

    if raw.name != image_name:
        candidates.append(image_dir / raw.name)

    candidates.append(image_dir / Path(image_name).name)

    # Common extension fallbacks.
    if raw.suffix == "":
        for ext in [".jpg", ".jpeg", ".png", ".webp"]:
            candidates.append(image_dir / f"{image_name}{ext}")

    result = []

    seen = set()

    for candidate in candidates:
        key = str(candidate).lower()

        if key in seen:
            continue

        seen.add(key)
        result.append(candidate)

    return result


def resolve_image_path(image_dir: Path, image_name: str) -> Optional[Path]:
    for candidate in possible_image_paths(image_dir, image_name):
        if candidate.exists() and candidate.is_file():
            return candidate

    return None


# ---------------------------------------------------------------------------
# Representative sampling
# ---------------------------------------------------------------------------


def deterministic_score(record: Dict[str, Any], seed: int) -> int:
    """
    Stable pseudo-random score.

    Using a hash instead of random.sample means repeated executions with the
    same seed and same input give the same selection.
    """
    key = (
        f"{seed}|"
        f"{record.get('item_id', '')}|"
        f"{record.get('image_name', '')}"
    )

    digest = hashlib.sha256(key.encode("utf-8")).hexdigest()

    return int(digest[:16], 16)


def select_representative_records(
    records: List[Dict[str, Any]],
    sample_size: int,
    seed: int,
) -> List[Dict[str, Any]]:
    if len(records) <= sample_size:
        return sorted(
            records,
            key=lambda r: (
                r.get("item_id", ""),
                r.get("image_name", ""),
            ),
        )

    ranked = sorted(
        records,
        key=lambda r: deterministic_score(r, seed),
    )

    return ranked[:sample_size]


# ---------------------------------------------------------------------------
# Image information
# ---------------------------------------------------------------------------


def get_image_info(path: Optional[Path]) -> Dict[str, Any]:
    result = {
        "exists": bool(path and path.exists()),
        "width": None,
        "height": None,
        "mode": None,
        "format": None,
        "bytes": None,
    }

    if not path or not path.exists():
        return result

    try:
        result["bytes"] = path.stat().st_size
    except OSError:
        pass

    if not PIL_AVAILABLE:
        return result

    try:
        with Image.open(path) as image:
            result["width"] = image.width
            result["height"] = image.height
            result["mode"] = image.mode
            result["format"] = image.format
    except Exception:
        pass

    return result


# ---------------------------------------------------------------------------
# Contact sheets
# ---------------------------------------------------------------------------


def load_font(size: int):
    if not PIL_AVAILABLE:
        return None

    candidates = [
        "arial.ttf",
        "Arial.ttf",
        "DejaVuSans.ttf",
    ]

    for name in candidates:
        try:
            return ImageFont.truetype(name, size)
        except Exception:
            continue

    return ImageFont.load_default()


def fit_image(image, width: int, height: int):
    image = image.convert("RGB")
    image.thumbnail(
        (width, height),
        Image.Resampling.LANCZOS,
    )

    canvas = Image.new(
        "RGB",
        (width, height),
        "white",
    )

    x = (width - image.width) // 2
    y = (height - image.height) // 2

    canvas.paste(image, (x, y))

    return canvas


def create_contact_sheet(
    records: List[Dict[str, Any]],
    image_dir: Path,
    output_path: Path,
    cols: int,
    thumb_width: int,
    thumb_height: int,
) -> Dict[str, Any]:
    if not PIL_AVAILABLE:
        return {
            "created": False,
            "reason": "Pillow is not installed",
            "images_used": 0,
        }

    if not records:
        return {
            "created": False,
            "reason": "No records",
            "images_used": 0,
        }

    rows = math.ceil(len(records) / cols)

    label_height = 38
    cell_width = thumb_width + DEFAULT_SHEET_PADDING * 2
    cell_height = (
        thumb_height
        + label_height
        + DEFAULT_SHEET_PADDING * 2
    )

    sheet_width = cols * cell_width
    sheet_height = rows * cell_height

    sheet = Image.new(
        "RGB",
        (sheet_width, sheet_height),
        "white",
    )

    draw = ImageDraw.Draw(sheet)

    font = load_font(13)
    small_font = load_font(11)

    used = 0

    for index, record in enumerate(records):
        image_path = resolve_image_path(
            image_dir,
            record.get("image_name", ""),
        )

        if not image_path:
            continue

        try:
            with Image.open(image_path) as source:
                image = fit_image(
                    source,
                    thumb_width,
                    thumb_height,
                )
        except Exception:
            continue

        row = index // cols
        col = index % cols

        x = (
            col * cell_width
            + DEFAULT_SHEET_PADDING
        )

        y = (
            row * cell_height
            + DEFAULT_SHEET_PADDING
        )

        sheet.paste(image, (x, y))

        item_id = normalize_text(record.get("item_id", ""))

        category = normalize_text(
            record.get("category_normalized")
            or record.get("category_original")
            or ""
        )

        label = item_id

        draw.text(
            (x, y + thumb_height + 4),
            label[:30],
            fill="black",
            font=font,
        )

        if category:
            draw.text(
                (x, y + thumb_height + 20),
                category[:28],
                fill="black",
                font=small_font,
            )

        used += 1

    ensure_dir(output_path.parent)
    sheet.save(output_path, quality=92)

    return {
        "created": True,
        "path": str(output_path),
        "images_used": used,
        "columns": cols,
        "rows": rows,
    }


# ---------------------------------------------------------------------------
# Review manifest
# ---------------------------------------------------------------------------


def build_review_record(
    record: Dict[str, Any],
    image_path: Optional[Path],
    selected_index: int,
) -> Dict[str, Any]:
    image_info = get_image_info(image_path)

    return {
        "review_id": (
            f"{slugify(record.get('item_id', 'item'))}"
            f"-{stable_hash(record.get('image_name', ''))}"
        ),
        "selected_index": selected_index,
        "item_id": record.get("item_id"),
        "image_name": record.get("image_name"),
        "image_path": (
            str(image_path)
            if image_path
            else None
        ),
        "category_original": record.get("category_original"),
        "category_normalized": record.get("category_normalized"),
        "domain": record.get("domain"),
        "aspect": record.get("aspect"),
        "type": record.get("type"),
        "outfit_role": record.get("outfit_role"),
        "image": image_info,

        # These are deliberately EMPTY.
        # They are review fields, not automatically inferred fields.
        "visual_review": {
            "category": {
                "status": "not_reviewed",
                "notes": "",
            },
            "silhouette": {
                "status": "not_reviewed",
                "notes": "",
            },
            "length": {
                "status": "not_reviewed",
                "notes": "",
            },
            "color": {
                "status": "not_reviewed",
                "notes": "",
            },
            "pattern": {
                "status": "not_reviewed",
                "notes": "",
            },
        },
    }


# ---------------------------------------------------------------------------
# Category report
# ---------------------------------------------------------------------------


def build_category_report(
    records: List[Dict[str, Any]],
    selected_records: List[Dict[str, Any]],
    image_dir: Path,
) -> Dict[str, Any]:
    original_categories = Counter(
        r.get("category_original", "")
        for r in records
        if r.get("category_original")
    )

    normalized_categories = Counter(
        r.get("category_normalized", "")
        for r in records
        if r.get("category_normalized")
    )

    domains = Counter(
        r.get("domain", "unknown")
        for r in records
    )

    existing_images = 0
    missing_images = 0

    for record in selected_records:
        path = resolve_image_path(
            image_dir,
            record.get("image_name", ""),
        )

        if path:
            existing_images += 1
        else:
            missing_images += 1

    return {
        "total_items": len(records),
        "selected_items": len(selected_records),
        "domains": dict(domains),
        "top_original_categories": dict(
            original_categories.most_common(30)
        ),
        "top_normalized_categories": dict(
            normalized_categories.most_common(30)
        ),
        "selected_images_existing": existing_images,
        "selected_images_missing": missing_images,
    }


# ---------------------------------------------------------------------------
# Main report
# ---------------------------------------------------------------------------


def make_text_report(
    total_records: int,
    filtered_records: List[Dict[str, Any]],
    category_reports: Dict[str, Dict[str, Any]],
    output_dir: Path,
    args: argparse.Namespace,
) -> str:
    lines: List[str] = []

    lines.append("SISFLOW / MARQO LEARNING COVERAGE REVIEW")
    lines.append("=" * 60)
    lines.append("")

    lines.append("Purpose")
    lines.append("-" * 60)
    lines.append(
        "Prepare representative visual samples for manual review "
        "of the first five learning operations."
    )
    lines.append("")

    lines.append("Learning operations")
    lines.append("-" * 60)

    for operation in LEARNING_OPERATIONS:
        lines.append(f"- {operation}")

    lines.append("")

    lines.append("Input")
    lines.append("-" * 60)
    lines.append(f"normalized-items: {args.input}")
    lines.append(f"images:           {args.image_dir}")
    lines.append("")

    lines.append("Selection")
    lines.append("-" * 60)
    lines.append(f"total input records: {total_records}")
    lines.append(f"filtered records:    {len(filtered_records)}")
    lines.append(f"sample per category: {args.sample_size}")
    lines.append(f"seed:                {args.seed}")
    lines.append("")

    lines.append("Category review")
    lines.append("-" * 60)

    for category in sorted(category_reports):
        report = category_reports[category]

        lines.append("")
        lines.append(category)
        lines.append(
            f"  total: {report['total_items']}"
        )
        lines.append(
            f"  selected: {report['selected_items']}"
        )
        lines.append(
            f"  images found: {report['selected_images_existing']}"
        )
        lines.append(
            f"  images missing: {report['selected_images_missing']}"
        )

    lines.append("")
    lines.append("Next step")
    lines.append("-" * 60)
    lines.append(
        "Open the generated contact sheets and manually evaluate "
        "whether each learning operation is visually usable."
    )
    lines.append("")
    lines.append(
        "Do NOT fill an operation as usable merely because the "
        "metadata contains the corresponding category."
    )
    lines.append("")
    lines.append(
        "The purpose of this report is to determine what the "
        "images can actually teach."
    )

    return "\n".join(lines) + "\n"


# ---------------------------------------------------------------------------
# CLI
# ---------------------------------------------------------------------------


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description=(
            "Create a visual review pack for Marqo Polyvore "
            "learning coverage."
        )
    )

    parser.add_argument(
        "--input",
        type=Path,
        default=DEFAULT_INPUT,
        help="Path to normalized-items.jsonl",
    )

    parser.add_argument(
        "--image-dir",
        type=Path,
        default=DEFAULT_IMAGE_DIR,
        help="Directory containing extracted images",
    )

    parser.add_argument(
        "--output",
        type=Path,
        default=DEFAULT_OUTPUT,
        help="Output coverage-review directory",
    )

    parser.add_argument(
        "--sample-size",
        type=int,
        default=DEFAULT_SAMPLE_SIZE,
        help=(
            "Maximum number of images selected per category "
            "(default: 50)"
        ),
    )

    parser.add_argument(
        "--sheet-cols",
        type=int,
        default=DEFAULT_SHEET_COLS,
        help="Number of columns in contact sheets",
    )

    parser.add_argument(
        "--seed",
        type=int,
        default=42,
        help="Stable sampling seed",
    )

    parser.add_argument(
        "--domain",
        type=str,
        default=None,
        help=(
            "Optional domain filter, e.g. fashion, beauty, "
            "environment"
        ),
    )

    parser.add_argument(
        "--category",
        type=str,
        default=None,
        help="Optional exact category filter",
    )

    parser.add_argument(
        "--all-categories",
        action="store_true",
        help=(
            "Create review folders for every category. "
            "Without this flag, only categories with at least "
            "one image are still processed; the flag is retained "
            "for explicitness."
        ),
    )

    parser.add_argument(
        "--clean",
        action="store_true",
        help="Delete previous coverage-review output first",
    )

    return parser.parse_args()


# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------


def main() -> int:
    args = parse_args()

    if args.sample_size < 1:
        print(
            "[ERROR] --sample-size must be >= 1",
            file=sys.stderr,
        )
        return 2

    if args.sheet_cols < 1:
        print(
            "[ERROR] --sheet-cols must be >= 1",
            file=sys.stderr,
        )
        return 2

    input_path = args.input.resolve()
    image_dir = args.image_dir.resolve()
    output_dir = args.output.resolve()

    print("=" * 70)
    print("SISFLOW / MARQO LEARNING COVERAGE ANALYZER")
    print("=" * 70)

    print(f"Input:      {input_path}")
    print(f"Images:     {image_dir}")
    print(f"Output:     {output_dir}")
    print(f"Sample:     {args.sample_size}")
    print(f"Seed:       {args.seed}")
    print("")

    if not input_path.exists():
        print(
            f"[ERROR] Input file does not exist:\n{input_path}",
            file=sys.stderr,
        )
        return 1

    if not image_dir.exists():
        print(
            f"[ERROR] Image directory does not exist:\n{image_dir}",
            file=sys.stderr,
        )
        return 1

    if args.clean and output_dir.exists():
        print(f"[CLEAN] Removing {output_dir}")
        shutil.rmtree(output_dir)

    ensure_dir(output_dir)

    if not PIL_AVAILABLE:
        print(
            "[WARN] Pillow is not installed."
        )
        print(
            "[WARN] Contact sheets will not be created."
        )
        print(
            "[WARN] Install with: python -m pip install Pillow"
        )
        print("")

    # ------------------------------------------------------------------
    # Read normalized records
    # ------------------------------------------------------------------

    print("[1/7] Reading normalized-items.jsonl ...")

    records: List[Dict[str, Any]] = []

    for index, item in enumerate(read_jsonl(input_path), 1):
        record = build_record(item, index)

        if not is_reviewable_domain(record["domain"]):
            continue

        if not record["image_name"]:
            continue

        records.append(record)

    print(f"      records loaded: {len(records)}")

    if not records:
        print(
            "[ERROR] No usable records found.",
            file=sys.stderr,
        )
        return 1

    # ------------------------------------------------------------------
    # Filters
    # ------------------------------------------------------------------

    filtered_records = [
        record
        for record in records
        if record_matches_domain(record, args.domain)
        and record_matches_category(record, args.category)
    ]

    print(
        f"      records after filters: {len(filtered_records)}"
    )

    if not filtered_records:
        print(
            "[ERROR] No records remain after filters.",
            file=sys.stderr,
        )
        return 1

    # ------------------------------------------------------------------
    # Group
    # ------------------------------------------------------------------

    print("[2/7] Grouping by category ...")

    grouped: Dict[str, List[Dict[str, Any]]] = defaultdict(list)

    for record in filtered_records:
        grouped[category_key(record)].append(record)

    print(f"      categories: {len(grouped)}")

    # ------------------------------------------------------------------
    # Select representatives
    # ------------------------------------------------------------------

    print("[3/7] Selecting representative images ...")

    selected_by_category: Dict[
        str,
        List[Dict[str, Any]],
    ] = {}

    all_selected: List[Dict[str, Any]] = []

    for category in sorted(grouped):
        selected = select_representative_records(
            grouped[category],
            args.sample_size,
            args.seed,
        )

        selected_by_category[category] = selected
        all_selected.extend(selected)

        print(
            f"      {category}: "
            f"{len(grouped[category])} -> {len(selected)}"
        )

    # ------------------------------------------------------------------
    # Create category folders
    # ------------------------------------------------------------------

    print("[4/7] Creating review folders ...")

    category_reports: Dict[str, Dict[str, Any]] = {}

    review_manifest: List[Dict[str, Any]] = []

    for category in sorted(selected_by_category):
        selected = selected_by_category[category]

        category_slug = slugify(category)

        category_dir = output_dir / category_slug
        image_output_dir = category_dir / "images"

        ensure_dir(category_dir)
        ensure_dir(image_output_dir)

        category_review_rows: List[Dict[str, Any]] = []

        for selected_index, record in enumerate(
            selected,
            1,
        ):
            source_path = resolve_image_path(
                image_dir,
                record.get("image_name", ""),
            )

            destination_path = None

            if source_path:
                source_name = source_path.name

                safe_name = (
                    f"{slugify(record.get('item_id', 'item'))}"
                    f"__{source_name}"
                )

                destination_path = (
                    image_output_dir / safe_name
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
                    destination_path = None

            review_record = build_review_record(
                record,
                source_path,
                selected_index,
            )

            review_record["review_image"] = (
                str(destination_path)
                if destination_path
                else None
            )

            category_review_rows.append(
                review_record
            )

            review_manifest.append(
                review_record
            )

        jsonl_write(
            category_dir / "items.jsonl",
            category_review_rows,
        )

        # --------------------------------------------------------------
        # Contact sheet
        # --------------------------------------------------------------

        print(
            f"      contact sheet: {category}"
        )

        sheet_path = category_dir / "contact-sheet.jpg"

        sheet_result = create_contact_sheet(
            selected,
            image_dir,
            sheet_path,
            args.sheet_cols,
            DEFAULT_THUMB_WIDTH,
            DEFAULT_THUMB_HEIGHT,
        )

        report = build_category_report(
            grouped[category],
            selected,
            image_dir,
        )

        report["category"] = category
        report["slug"] = category_slug
        report["contact_sheet"] = sheet_result

        category_reports[category] = report

        json_dump(
            category_dir / "report.json",
            report,
        )

    # ------------------------------------------------------------------
    # Global selected manifest
    # ------------------------------------------------------------------

    print("[5/7] Writing selected-items.jsonl ...")

    jsonl_write(
        output_dir / "selected-items.jsonl",
        all_selected,
    )

    print("[6/7] Writing review-manifest.jsonl ...")

    jsonl_write(
        output_dir / "review-manifest.jsonl",
        review_manifest,
    )

    # ------------------------------------------------------------------
    # Global category report
    # ------------------------------------------------------------------

    print("[7/7] Writing reports ...")

    domain_counts = Counter(
        record.get("domain", "unknown")
        for record in filtered_records
    )

    original_category_counts = Counter(
        record.get("category_original", "")
        for record in filtered_records
        if record.get("category_original")
    )

    normalized_category_counts = Counter(
        record.get("category_normalized", "")
        for record in filtered_records
        if record.get("category_normalized")
    )

    missing_image_records = []

    for record in all_selected:
        if not resolve_image_path(
            image_dir,
            record.get("image_name", ""),
        ):
            missing_image_records.append(record)

    global_report = {
        "schema_version": "1.0",
        "purpose": (
            "Visual review preparation for the first "
            "SisFlow learning-coverage pass."
        ),
        "learning_operations": LEARNING_OPERATIONS,
        "input": {
            "normalized_items": str(input_path),
            "image_dir": str(image_dir),
        },
        "output": {
            "directory": str(output_dir),
        },
        "selection": {
            "seed": args.seed,
            "sample_size_per_category": args.sample_size,
            "sheet_columns": args.sheet_cols,
            "domain_filter": args.domain,
            "category_filter": args.category,
        },
        "counts": {
            "records_loaded": len(records),
            "records_filtered": len(filtered_records),
            "categories": len(grouped),
            "selected_records": len(all_selected),
            "missing_selected_images": len(
                missing_image_records
            ),
        },
        "domains": dict(domain_counts),
        "top_original_categories": dict(
            original_category_counts.most_common(100)
        ),
        "top_normalized_categories": dict(
            normalized_category_counts.most_common(100)
        ),
        "categories": category_reports,
        "missing_selected_images": [
            {
                "item_id": r.get("item_id"),
                "image_name": r.get("image_name"),
                "category": category_key(r),
            }
            for r in missing_image_records
        ],
        "manual_review_schema": {
            operation: {
                "status_values": [
                    "not_reviewed",
                    "usable",
                    "partially_usable",
                    "not_usable",
                ],
                "notes": "",
            }
            for operation in LEARNING_OPERATIONS
        },
    }

    json_dump(
        output_dir / "report.json",
        global_report,
    )

    json_dump(
        output_dir / "categories.json",
        {
            category: {
                "total": len(grouped[category]),
                "selected": len(
                    selected_by_category[category]
                ),
                "domain": (
                    selected_by_category[category][0].get(
                        "domain",
                        "unknown",
                    )
                    if selected_by_category[category]
                    else "unknown"
                ),
            }
            for category in sorted(grouped)
        },
    )

    report_text = make_text_report(
        total_records=len(records),
        filtered_records=filtered_records,
        category_reports=category_reports,
        output_dir=output_dir,
        args=args,
    )

    (output_dir / "report.txt").write_text(
        report_text,
        encoding="utf-8",
    )

    # ------------------------------------------------------------------
    # Final output
    # ------------------------------------------------------------------

    print("")
    print("=" * 70)
    print("DONE")
    print("=" * 70)
    print(f"Categories:        {len(grouped)}")
    print(f"Input records:     {len(records)}")
    print(f"Filtered records:  {len(filtered_records)}")
    print(f"Selected records:  {len(all_selected)}")
    print(
        f"Missing images:    {len(missing_image_records)}"
    )
    print("")
    print(f"Review directory:")
    print(f"  {output_dir}")
    print("")
    print("Important files:")
    print(
        f"  {output_dir / 'report.txt'}"
    )
    print(
        f"  {output_dir / 'report.json'}"
    )
    print(
        f"  {output_dir / 'review-manifest.jsonl'}"
    )
    print(
        f"  {output_dir / 'selected-items.jsonl'}"
    )
    print("")
    print(
        "Open the category folders and inspect the "
        "contact-sheet.jpg files."
    )

    return 0


if __name__ == "__main__":
    raise SystemExit(main())