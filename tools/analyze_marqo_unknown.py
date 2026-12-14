# tools/analyze_marqo_unknown.py

import json
import argparse
from collections import Counter, defaultdict


def main():

    parser = argparse.ArgumentParser()

    parser.add_argument(
        "--input",
        required=True
    )

    args = parser.parse_args()


    categories = Counter()
    examples = defaultdict(list)


    with open(
        args.input,
        encoding="utf8"
    ) as f:

        for line in f:

            item = json.loads(line)

            sf = item.get(
                "sisflow",
                {}
            )


            if sf.get("domain") == "unknown":

                cat = item.get(
                    "category",
                    ""
                )

                categories[cat] += 1


                if len(examples[cat]) < 3:

                    examples[cat].append(
                        item.get("text","")
                    )


    print()
    print("="*70)
    print("MARQO UNKNOWN ANALYSIS")
    print("="*70)
    print()


    for cat,count in categories.most_common(100):

        print(
            f"{count:5} {cat}"
        )

        for ex in examples[cat]:

            print(
                "      ",
                ex
            )


if __name__=="__main__":
    main()