
from pathlib import Path
import argparse
import json
from collections import defaultdict


def main():

    parser = argparse.ArgumentParser(
        description=(
            "Take N examples from each dataset type "
            "from all metadata.json files"
        )
    )

    parser.add_argument(
        "root",
        type=Path,
        help="Root EXTRACTED directory",
    )

    parser.add_argument(
        "-n",
        "--count",
        type=int,
        default=2,
        help="Examples per dataset type (default: 2)",
    )

    parser.add_argument(
        "-o",
        "--output",
        type=Path,
        default=Path("metadata-samples-by-type.json"),
        help="Output JSON",
    )

    args = parser.parse_args()


    if not args.root.exists():
        raise SystemExit(
            f"Directory not found:\n{args.root}"
        )


    metadata_files = sorted(
        args.root.rglob("metadata.json")
    )


    print("=" * 80)
    print("METADATA SAMPLE BY DATASET TYPE")
    print("=" * 80)

    print(f"Root: {args.root}")
    print(f"Metadata files: {len(metadata_files)}")
    print()


    # dataset -> examples
    samples = defaultdict(list)


    for metadata_file in metadata_files:

        try:

            with metadata_file.open(
                "r",
                encoding="utf-8",
            ) as f:

                data = json.load(f)

        except Exception as e:
            print(
                f"ERROR reading {metadata_file}: {e}"
            )
            continue


        dataset = data.get(
            "dataset",
            "unknown"
        )


        if len(samples[dataset]) >= args.count:
            continue


        records = data.get(
            "records",
            []
        )


        for record in records:

            if len(samples[dataset]) >= args.count:
                break


            samples[dataset].append(
                {
                    "source_metadata": str(
                        metadata_file
                    ),
                    "record": record,
                }
            )


    # преобразуем в обычный dict
    result = {}

    for dataset, items in sorted(samples.items()):

        result[dataset] = items

        print(
            f"{dataset}: {len(items)} samples"
        )


    with args.output.open(
        "w",
        encoding="utf-8",
    ) as f:

        json.dump(
            result,
            f,
            ensure_ascii=False,
            indent=2,
        )


    print()
    print("=" * 80)
    print("DONE")
    print("=" * 80)

    print(
        f"Output: {args.output}"
    )


if __name__ == "__main__":
    main()

