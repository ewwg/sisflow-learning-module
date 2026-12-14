import json
import sys
from pathlib import Path
from collections import defaultdict


def type_name(value):
    if value is None:
        return "null"
    if isinstance(value, bool):
        return "bool"
    if isinstance(value, int):
        return "int"
    if isinstance(value, float):
        return "float"
    if isinstance(value, str):
        return "string"
    if isinstance(value, list):
        return "array"
    if isinstance(value, dict):
        return "object"
    return type(value).__name__


def walk(value, path, result):
    t = type_name(value)

    if t not in ("object", "array"):
        result[path].add(t)
        return

    if t == "object":
        for key, child in value.items():
            child_path = f"{path}.{key}" if path else key
            walk(child, child_path, result)

    elif t == "array":
        result[path].add("array")

        for child in value:
            if isinstance(child, dict):
                for key, item in child.items():
                    child_path = f"{path}[].{key}"
                    walk(item, child_path, result)
            else:
                walk(child, f"{path}[]", result)


def main():
    if len(sys.argv) != 2:
        print("Usage: python check-json-types.py <directory>")
        sys.exit(1)

    root = Path(sys.argv[1])

    if not root.is_dir():
        print(f"Not a directory: {root}")
        sys.exit(1)

    types = defaultdict(set)
    files = defaultdict(set)

    json_files = sorted(root.glob("*.json"))

    print(f"JSON files: {len(json_files)}")
    print()

    for path in json_files:
        try:
            with path.open("r", encoding="utf-8") as f:
                data = json.load(f)
        except Exception as e:
            print(f"INVALID JSON: {path.name}")
            print(f"  {e}")
            print()
            continue

        local = defaultdict(set)
        walk(data, "", local)

        for field, field_types in local.items():
            types[field].update(field_types)

            for field_type in field_types:
                files[(field, field_type)].add(path.name)

    print("FIELDS WITH MULTIPLE TYPES")
    print("=" * 80)

    found = False

    for field in sorted(types):
        if len(types[field]) > 1:
            found = True

            print()
            print(field)
            print("  types:", ", ".join(sorted(types[field])))

            for field_type in sorted(types[field]):
                names = sorted(files[(field, field_type)])
                print(f"  {field_type}:")
                for name in names:
                    print(f"    {name}")

    if not found:
        print("NONE")

    print()
    print("=" * 80)
    print("ALL FIELD TYPES")
    print("=" * 80)

    for field in sorted(types):
        print(f"{field}: {', '.join(sorted(types[field]))}")


if __name__ == "__main__":
    main()