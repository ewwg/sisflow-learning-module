from pathlib import Path
import pandas as pd


ROOT = Path(
    r"C:\GO\SISFLOW-LEARNING-MODULE-V2\DATASETS\hm_ecommerce_products"
)


parquet_files = list(
    ROOT.rglob("*.parquet")
)


print("=" * 80)
print("HM ECOMMERCE PRODUCTS")
print("=" * 80)

print(f"Parquet files: {len(parquet_files)}")
print()


for path in parquet_files:

    print("=" * 80)
    print(path)
    print("=" * 80)

    df = pd.read_parquet(path)

    print()
    print("ROWS:", len(df))
    print()
    print("COLUMNS:")

    for column in df.columns:
        print(
            f"  {column:30} "
            f"{df[column].dtype}"
        )

    print()
    print("FIRST ROW:")
    print(
        df.iloc[0].to_dict()
    )

    print()

