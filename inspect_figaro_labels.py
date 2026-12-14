import pandas as pd

path = "datasets/figaro1k/data/train-00000-of-00001.parquet"

df = pd.read_parquet(path)

print(df["hairstyle"].value_counts())

print("\nВсего классов:")
print(df["hairstyle"].nunique())