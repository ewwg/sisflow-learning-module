# tools/reclassify_marqo_categories.py

import json
import argparse
from collections import Counter
from pathlib import Path


# ============================================================
# SISFLOW TAXONOMY
# ============================================================

def make(domain, aspect=None, type_=None, role=None):

    return {
        "domain": domain,
        "aspect": aspect,
        "type": type_,
        "outfit_role": role
    }


CATEGORY_MAP = {


# ==========================
# CLOTHING
# ==========================

"Dresses": make("fashion","clothing","dress","one_piece"),
"Skirts": make("fashion","clothing","skirt","bottom"),
"Pants": make("fashion","clothing","pants","bottom"),
"Jeans": make("fashion","clothing","jeans","bottom"),

"T-Shirts": make("fashion","clothing","tshirt","top"),
"Cardigans": make("fashion","clothing","cardigan","outerwear"),
"Sweatshirts": make("fashion","clothing","sweatshirt","top"),
"Leggings": make("fashion","clothing","leggings","bottom"),
"Vests": make("fashion","clothing","vest","outerwear"),
"Bras": make("fashion","clothing","bra","underwear"),
"Tights": make("fashion","clothing","tights","underwear"),
"Socks": make("fashion","clothing","socks","underwear"),

"Knee Length Skirts": make("fashion","clothing","skirt","bottom"),
"Mini Skirts": make("fashion","clothing","mini_skirt","bottom"),
"Long Skirts": make("fashion","clothing","long_skirt","bottom"),


# ==========================
# OUTERWEAR
# ==========================

"Jackets": make("fashion","outerwear","jacket","outerwear"),
"Coats": make("fashion","outerwear","coat","outerwear"),
"Outerwear": make("fashion","outerwear","outerwear", "outerwear"),


# ==========================
# FOOTWEAR
# ==========================

"Shoes": make("fashion","footwear","shoe","footwear"),
"Pumps": make("fashion","footwear","pump","footwear"),
"Sandals": make("fashion","footwear","sandal","footwear"),
"Sneakers": make("fashion","footwear","sneaker","footwear"),
"Flats": make("fashion","footwear","flat","footwear"),
"Ankle Booties": make("fashion","footwear","ankle_boot","footwear"),
"Loafers & Moccasins": make("fashion","footwear","loafer","footwear"),



# ==========================
# JEWELRY / ACCESSORIES
# ==========================

"Necklaces": make("fashion","jewelry","necklace","accessory"),
"Earrings": make("fashion","jewelry","earrings","accessory"),
"Bracelets & Bangles": make("fashion","jewelry","bracelet","accessory"),
"Rings": make("fashion","jewelry","ring","accessory"),
"Jewelry": make("fashion","jewelry","jewelry","accessory"),

"Sunglasses": make("fashion","accessory","sunglasses","accessory"),
"Hats": make("fashion","accessory","hat","accessory"),
"Scarves": make("fashion","accessory","scarf","accessory"),
"Belts": make("fashion","accessory","belt","accessory"),
"Hair Accessories": make("fashion","accessory","hair_accessory","accessory"),



# ==========================
# BAGS
# ==========================

"Clutches": make("fashion","bag","clutch","accessory"),
"Tote Bags": make("fashion","bag","tote","accessory"),
"Backpacks": make("fashion","bag","backpack","accessory"),
"Shoulder Bags": make("fashion","bag","shoulder_bag","accessory"),
"Wallets": make("fashion","bag","wallet","accessory"),



# ==========================
# BEAUTY
# ==========================

"Eyeshadow": make("beauty","makeup","eyeshadow"),
"Eyeliner": make("beauty","makeup","eyeliner"),
"Mascara": make("beauty","makeup","mascara"),
"Lipstick": make("beauty","makeup","lipstick"),
"Face Makeup": make("beauty","makeup","face"),
"Nail Polish": make("beauty","nails","nail_polish"),
"Nail Treatments": make("beauty","nails","nail_treatment"),
"Fragrance": make("beauty","fragrance","perfume"),



# ==========================
# ENVIRONMENT
# ==========================

"Home Decor": make("environment","decor","home"),
"Floral Decor": make("environment","decor","flowers"),
"Throw Pillows": make("environment","decor","pillow"),
"Accent Tables": make("environment","furniture","table"),
"Accent Chairs": make("environment","furniture","chair"),
"Sofas": make("environment","furniture","sofa"),
"Ceiling Lights": make("environment","lighting","lamp"),


}



# ============================================================
# TEXT FALLBACK
# ============================================================

TEXT_RULES = {


"watch": make("fashion","accessory","watch","accessory"),

"necklace": make("fashion","jewelry","necklace","accessory"),
"earring": make("fashion","jewelry","earrings","accessory"),
"ring": make("fashion","jewelry","ring","accessory"),
"bracelet": make("fashion","jewelry","bracelet","accessory"),

"shoe": make("fashion","footwear","shoe","footwear"),
"heel": make("fashion","footwear","heel","footwear"),
"sandal": make("fashion","footwear","sandal","footwear"),
"sneaker": make("fashion","footwear","sneaker","footwear"),

"bag": make("fashion","bag","bag","accessory"),
"clutch": make("fashion","bag","clutch","accessory"),

"lipstick": make("beauty","makeup","lipstick"),
"mascara": make("beauty","makeup","mascara"),
"eyeliner": make("beauty","makeup","eyeliner"),
"perfume": make("beauty","fragrance","perfume"),

"sofa": make("environment","furniture","sofa"),
"chair": make("environment","furniture","chair"),
"lamp": make("environment","lighting","lamp")

}

FASHION_CATEGORIES = {
    # tops
    "Tops",
    "Tank Tops",
    "T-Shirts",
    "Blouses",
    "Sweaters",
    "Cardigans",
    "Sweatshirts",
    "Hoodies",
    "Tunics",

    # bottoms
    "Shorts",
    "Skinny Jeans",
    "Boyfriend Jeans",
    "Straight Leg Jeans",
    "Bootcut Jeans",
    "Knee Length Skirts",
    "Mini Skirts",
    "Long Skirts",
    "Activewear Pants",
    "Capri & Cropped Pants",

    # dresses
    "Day Dresses",
    "Cocktail Dresses",
    "Gowns",
    "Rompers",
    "Jumpsuits",
    "One Piece Swimsuits",
    "Bikinis",
    "Bikini Tops",
    "Bikini Bottoms",

    # outerwear
    "Blazers",
    "Outerwear",
    "Vests",

    # shoes
    "Pumps",
    "Sandals",
    "Sneakers",
    "Boots",
    "Knee High Boots",
    "Mid Calf Boots",
    "Over-The-Knee Boots",
    "Ankle Booties",
    "Flats",
    "Loafers & Moccasins",
    "Oxfords",
    "Slippers",
    "Flip Flops",

    # accessories fashion
    "Necklaces",
    "Earrings",
    "Bracelets & Bangles",
    "Rings",
    "Brooches",
    "Charms & Pendants",
    "Belts",
    "Scarves",
    "Hats",
    "Men's Hats",

    # bags
    "Handbags",
    "Tote Bags",
    "Shoulder Bags",
    "Clutches",
    "Backpacks",
    "Messenger Bags",
    "Wallets",
    "Bags",

    # eyewear
    "Sunglasses",
    "Eyeglasses",

    # hosiery
    "Tights",
    "Leggings",
    "Socks",
    "Bras",
    "Panties & Thongs",
    "Gloves",
}

BEAUTY_CATEGORIES = {

    "Eyeshadow",
    "Eyeliner",
    "Eye Makeup",
    "Mascara",

    "Blush",
    "Foundation",
    "Face Powder",
    "Concealer",

    "Lipstick",
    "Lip Gloss",
    "Lip Makeup",
    "Lip Treatments",

    "Makeup",
    "Beauty Products",
    "Makeup Brushes",

    "Nail Polish",
    "Nail Treatments",
    "Nail Care",

    "Hair Accessories",
    "Haircare",
    "Hair Styling Tools",
    "Blow Dryers & Irons",

    "Fragrance",
    "Body Moisturizers",
    "Body Cleansers",

}

ENVIRONMENT_CATEGORIES = {

    "Accent Tables",
    "Accent Chairs",
    "Sofas",
    "Rugs",
    "Throw Pillows",

    "Floral Decor",
    "Home Decor",
    "Vases",
    "Mirrors",
    "Clocks",

    "Ceiling Lights",
    "Lighting",

    "Blankets",
    "Curtains",
    "Wallpaper",

    "Kitchen & Dining",
    "Drinkware",
    "Dinnerware",
    "Serveware",
    "Table Linens",

    "Small Storage",
    "Storage & Shelves",
    "Ottomans",
    "Outdoor Decor",

}


IGNORE_CATEGORIES = {

    "Font",
    "Books",
    "Toys",
    "Baby",
    "Girls",
    "Boys",
    "Kids",

    "Food & Drink",
    "Electronics",
    "Sports & Outdoors",

    "Stationery",
    "Office Accessories",

    "Media",

}




def classify(category, text):

    if category in CATEGORY_MAP:
        return CATEGORY_MAP[category]


    text = text.lower()


    for key,value in TEXT_RULES.items():

        if key in text:
            return value


    return make("unknown")



# ============================================================
# MAIN
# ============================================================


def main():

    parser = argparse.ArgumentParser()

    parser.add_argument(
        "--input",
        default="./datasets/marqo-polyvore/extracted/shard-00000/metadata.jsonl"
    )

    parser.add_argument(
        "--output",
        default="./datasets/marqo-polyvore/extracted/shard-00000/normalized-items.jsonl"
    )


    args = parser.parse_args()


    counts = Counter()


    out = Path(args.output)

    report = out.parent / "normalized-report.json"


    with open(args.input,encoding="utf8") as src, \
         open(out,"w",encoding="utf8") as dst:


        for line in src:

            item=json.loads(line)


            sf = classify(
                item.get("category",""),
                item.get("text","")
            )


            item["category_original"] = item.get("category")

            item["sisflow"] = sf


            counts[
                sf["domain"]
            ] += 1


            dst.write(
                json.dumps(
                    item,
                    ensure_ascii=False
                )
                + "\n"
            )


    result={

        "total":
            sum(counts.values()),

        "domains":
            counts

    }


    with open(
        report,
        "w",
        encoding="utf8"
    ) as f:

        json.dump(
            result,
            f,
            indent=2,
            ensure_ascii=False
        )


    print()
    print("="*70)
    print("MARQO POLYVORE SISFLOW RECLASSIFICATION")
    print("="*70)
    print()


    for k,v in counts.most_common():

        print(
            f"{k:<18} {v}"
        )


    print()
    print("OUTPUT:")
    print(out)
    print(report)



if __name__=="__main__":
    main()