from pathlib import Path

from huggingface_hub import hf_hub_download


REPO_ID = "Marqo/polyvore"
FILENAME = "data/data-00000-of-00006.parquet"

OUT_DIR = Path(
    r"C:\Go\sisflow-learning-module-v2\datasets\marqo-polyvore"
)

OUT_DIR.mkdir(
    parents=True,
    exist_ok=True
)

print("Downloading:")
print(FILENAME)
print()

path = hf_hub_download(
    repo_id=REPO_ID,
    filename=FILENAME,
    repo_type="dataset",
    local_dir=str(OUT_DIR),
)

print()
print("DONE")
print("FILE:")
print(path)