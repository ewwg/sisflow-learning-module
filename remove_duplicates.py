from pathlib import Path
import argparse


def main():
    parser = argparse.ArgumentParser(
        description="Remove duplicate 6-digit image files."
    )

    parser.add_argument(
        "root",
        type=Path,
        help="Root directory to scan",
    )

    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Show files that would be deleted without deleting them",
    )

    args = parser.parse_args()

    root = args.root

    if not root.exists():
        raise SystemExit(
            f"ERROR: directory does not exist:\n{root}"
        )

    if not root.is_dir():
        raise SystemExit(
            f"ERROR: path is not a directory:\n{root}"
        )

    deleted = 0
    found = 0

    print("=" * 80)
    print("DUPLICATE IMAGE CLEANUP")
    print("=" * 80)
    print(f"Root: {root}")

    if args.dry_run:
        print("Mode: DRY RUN")
    else:
        print("Mode: DELETE")

    print()

    # Ищем все JPG рекурсивно
    for file in root.rglob("*.jpg"):

        stem = file.stem

        # Нас интересуют только имена вида:
        #
        # 000001
        # 000002
        # 000013
        #
        # то есть ровно 6 цифр.
        if not stem.isdigit():
            continue

        if len(stem) != 6:
            continue

        number = int(stem)

        # Соответствующее короткое имя:
        #
        # 000013.jpg -> 013.jpg
        short_name = f"{number:03d}.jpg"

        short_file = file.parent / short_name

        # Удаляем только если короткая версия действительно существует.
        if not short_file.exists():
            continue

        found += 1

        print(f"DUPLICATE: {file}")
        print(f"           KEEP: {short_file}")

        if not args.dry_run:
            file.unlink()
            deleted += 1

    print()
    print("=" * 80)

    if args.dry_run:
        print(f"Duplicates found: {found}")
        print("Nothing was deleted.")
    else:
        print(f"Duplicates found: {found}")
        print(f"Deleted:          {deleted}")

    print("=" * 80)


if __name__ == "__main__":
    main()

