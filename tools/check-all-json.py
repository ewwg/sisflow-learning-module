import argparse
import json
import sys
from pathlib import Path


def show_error_context(path: Path, error: json.JSONDecodeError, context: int):
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except UnicodeDecodeError:
        lines = path.read_text(encoding="utf-8-sig").splitlines()

    line_no = error.lineno
    column = error.colno

    start = max(1, line_no - context)
    end = min(len(lines), line_no + context)

    print(f"         line:   {line_no}")
    print(f"         column: {column}")
    print(f"         char:   {error.pos}")
    print(f"         error:  {error.msg}")
    print()
    print("         context:")

    for number in range(start, end + 1):
        prefix = "   >>> " if number == line_no else "       "
        print(f"{prefix}{number:6}: {lines[number - 1]}")

        if number == line_no:
            print(
                "       "
                + " " * 8
                + " " * (column - 1)
                + "^"
            )

    print()


def validate_file(path: Path, context: int):
    try:
        text = path.read_text(encoding="utf-8")
    except UnicodeDecodeError as exc:
        print(f"ERROR    {path.name}")
        print(f"         encoding error: {exc}")
        print()
        return False

    try:
        json.loads(text)
        return True

    except json.JSONDecodeError as exc:
        print(f"ERROR    {path.name}")
        show_error_context(path, exc, context)
        return False

    except Exception as exc:
        print(f"ERROR    {path.name}")
        print(f"         {type(exc).__name__}: {exc}")
        print()
        return False


def collect_files(path: Path):
    if path.is_file():
        return [path]

    if path.is_dir():
        return sorted(path.rglob("*.json"))

    print(f"Path does not exist: {path}", file=sys.stderr)
    sys.exit(1)


def main():
    parser = argparse.ArgumentParser(
        description="Validate all JSON files in a directory."
    )

    parser.add_argument(
        "path",
        help="Directory containing JSON files or a single JSON file",
    )

    parser.add_argument(
        "--context",
        type=int,
        default=8,
        help="Number of lines shown before/after an error (default: 8)",
    )

    args = parser.parse_args()

    path = Path(args.path)

    if args.context < 0:
        print("--context must be >= 0", file=sys.stderr)
        sys.exit(1)

    files = collect_files(path)

    if not files:
        print("No JSON files found.")
        return

    total = len(files)
    valid = 0
    invalid = 0

    print(f"JSON files: {total}")
    print()

    for file_path in files:
        ok = validate_file(file_path, args.context)

        if ok:
            valid += 1
            print(f"OK       {file_path.name}")
        else:
            invalid += 1

    print()
    print("=" * 60)
    print(f"TOTAL:   {total}")
    print(f"VALID:   {valid}")
    print(f"INVALID: {invalid}")
    print("=" * 60)

    if invalid:
        sys.exit(1)


if __name__ == "__main__":
    main()
    