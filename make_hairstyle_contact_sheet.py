from pathlib import Path
from PIL import Image, ImageDraw, ImageFont
import math


ROOT = Path(__file__).resolve().parent
SOURCE = ROOT / "datasets" / "hairstyle40" / "core" / "image"
OUTPUT = ROOT / "hairstyle40_contact_sheet.jpg"

COLS = 4
CELL_W = 360
CELL_H = 320
IMAGE_SIZE = 260
PADDING = 20
HEADER_H = 40
BACKGROUND = "white"
TEXT_COLOR = "black"


def get_font(size):
    candidates = [
        "C:/Windows/Fonts/arial.ttf",
        "C:/Windows/Fonts/segoeui.ttf",
        "C:/Windows/Fonts/calibri.ttf",
    ]

    for path in candidates:
        if Path(path).exists():
            return ImageFont.truetype(path, size)

    return ImageFont.load_default()


def find_first_image(class_dir):
    extensions = {".jpg", ".jpeg", ".png", ".webp"}

    files = sorted(
        p for p in class_dir.iterdir()
        if p.is_file() and p.suffix.lower() in extensions
    )

    return files[0] if files else None


def fit_image(path):
    image = Image.open(path).convert("RGB")
    image.thumbnail((IMAGE_SIZE, IMAGE_SIZE))

    canvas = Image.new(
        "RGB",
        (IMAGE_SIZE, IMAGE_SIZE),
        "white",
    )

    x = (IMAGE_SIZE - image.width) // 2
    y = (IMAGE_SIZE - image.height) // 2

    canvas.paste(image, (x, y))

    return canvas


def main():
    if not SOURCE.exists():
        raise SystemExit(
            f"Directory not found:\n{SOURCE}"
        )

    classes = sorted(
        p for p in SOURCE.iterdir()
        if p.is_dir()
    )

    if not classes:
        raise SystemExit(
            f"No class directories found:\n{SOURCE}"
        )

    rows = math.ceil(len(classes) / COLS)

    sheet_w = COLS * CELL_W
    sheet_h = HEADER_H + rows * CELL_H

    sheet = Image.new(
        "RGB",
        (sheet_w, sheet_h),
        BACKGROUND,
    )

    draw = ImageDraw.Draw(sheet)

    title_font = get_font(18)
    label_font = get_font(16)

    for index, class_dir in enumerate(classes):
        row = index // COLS
        col = index % COLS

        x0 = col * CELL_W
        y0 = HEADER_H + row * CELL_H

        image_path = find_first_image(class_dir)

        if image_path is not None:
            try:
                image = fit_image(image_path)

                image_x = (
                    x0
                    + (CELL_W - IMAGE_SIZE) // 2
                )

                image_y = y0 + 12

                sheet.paste(
                    image,
                    (image_x, image_y),
                )

            except Exception as exc:
                print(
                    f"Cannot read {image_path}: {exc}"
                )

        label = class_dir.name

        bbox = draw.textbbox(
            (0, 0),
            label,
            font=label_font,
        )

        text_w = bbox[2] - bbox[0]

        text_x = (
            x0
            + (CELL_W - text_w) // 2
        )

        text_y = y0 + IMAGE_SIZE + 28

        draw.text(
            (text_x, text_y),
            label,
            fill=TEXT_COLOR,
            font=label_font,
        )

        # Small class number
        number = str(index + 1)

        draw.text(
            (x0 + 10, y0 + 10),
            number,
            fill=TEXT_COLOR,
            font=title_font,
        )

    sheet.save(
        OUTPUT,
        quality=95,
    )

    print()
    print(f"Classes: {len(classes)}")
    print(f"Output:  {OUTPUT}")
    print()


if __name__ == "__main__":
    main()