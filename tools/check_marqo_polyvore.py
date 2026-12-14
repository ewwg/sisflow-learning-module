from datasets import load_dataset

print("Loading Marqo/polyvore...")
ds = load_dataset(
    "Marqo/polyvore",
    split="data",
    streaming=True
)

print("Dataset loaded.")

for i, row in enumerate(ds):

    image = row["image"]

    print()
    print(f"ITEM {i + 1}")
    print("item_ID:", row["item_ID"])
    print("category:", row["category"])
    print("text:", row["text"])
    print("image type:", type(image))
    print("image size:", image.size)
    print("image mode:", image.mode)

    if i >= 9:
        break