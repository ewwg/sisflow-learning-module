
from pathlib import Path
import argparse
import json


def main():

    parser = argparse.ArgumentParser(
        description="Extract sample records from all metadata.json files"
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
        help="Number of examples from each metadata.json",
    )

    parser.add_argument(
        "-o",
        "--output",
        type=Path,
        default=Path("metadata-samples.json"),
        help="Output JSON file",
    )

    args = parser.parse_args()


    root = args.root

    if not root.exists():
        raise SystemExit(
            f"Directory not found:\n{root}"
        )


    metadata_files = sorted(
        root.rglob("metadata.json")
    )


    print("=" * 80)
    print("METADATA SAMPLE EXTRACTOR")
    print("=" * 80)

    print(f"Root:  {root}")
    print(f"Files: {len(metadata_files)}")
    print(f"Take:  {args.count} examples")
    print()


    samples = []


    for metadata_file in metadata_files:

        print(f"Reading: {metadata_file}")


        try:
            with metadata_file.open(
                "r",
                encoding="utf-8",
            ) as f:

                data = json.load(f)

        except Exception as e:
            print(
                f"  ERROR: {e}"
            )
            continue


        records = data.get(
            "records",
            []
        )


        for record in records[:args.count]:

            samples.append(
                {
                    "source_metadata": str(
                        metadata_file
                    ),
                    "dataset": data.get(
                        "dataset"
                    ),
                    "parquet": data.get(
                        "parquet",
                        {}
                    ).get(
                        "file"
                    ),
                    "record": record,
                }
            )


    with args.output.open(
        "w",
        encoding="utf-8",
    ) as f:

        json.dump(
            samples,
            f,
            ensure_ascii=False,
            indent=2,
        )


    print()
    print("=" * 80)
    print("DONE")
    print("=" * 80)

    print(
        f"Samples: {len(samples)}"
    )

    print(
        f"Output:  {args.output}"
    )


if __name__ == "__main__":
    main()

