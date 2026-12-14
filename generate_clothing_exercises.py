import argparse
import json
import random
from pathlib import Path
from typing import Any


# ============================================================
# Helpers
# ============================================================

def load_json(path: Path) -> Any:
    with path.open("r", encoding="utf-8") as f:
        return json.load(f)


def save_json(path: Path, data: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=2)


def as_list(value: Any) -> list:
    if value is None:
        return []
    if isinstance(value, list):
        return value
    return [value]


def normalize_value(value: Any) -> str:
    if isinstance(value, dict):
        return json.dumps(value, ensure_ascii=False, sort_keys=True)
    return str(value)


def unique(values: list[Any]) -> list[Any]:
    result = []
    seen = set()

    for value in values:
        key = normalize_value(value)
        if key not in seen:
            seen.add(key)
            result.append(value)

    return result


def first_value(value: Any) -> Any:
    values = as_list(value)
    return values[0] if values else None


# ============================================================
# Operation metadata
# ============================================================

OPERATIONS = {
    # Recognition
    "identify_item": {
        "type": "recognition",
        "attributes": ["name"],
    },
    "identify_category": {
        "type": "recognition",
        "attributes": ["category"],
    },
    "identify_type": {
        "type": "recognition",
        "attributes": ["type"],
    },

    # Attributes
    "identify_color": {
        "type": "attribute",
        "attributes": ["color"],
    },
    "identify_material": {
        "type": "attribute",
        "attributes": ["material"],
    },
    "identify_pattern": {
        "type": "attribute",
        "attributes": ["pattern"],
    },
    "identify_texture": {
        "type": "attribute",
        "attributes": ["texture"],
    },
    "identify_finish": {
        "type": "attribute",
        "attributes": ["finish"],
    },
    "identify_silhouette": {
        "type": "attribute",
        "attributes": ["silhouette"],
    },
    "identify_fit": {
        "type": "attribute",
        "attributes": ["fit"],
    },
    "identify_length": {
        "type": "attribute",
        "attributes": ["length"],
    },
    "identify_neckline": {
        "type": "attribute",
        "attributes": ["neckline"],
    },
    "identify_collar": {
        "type": "attribute",
        "attributes": ["collar"],
    },
    "identify_sleeves": {
        "type": "attribute",
        "attributes": ["sleeves"],
    },
    "identify_shoulders": {
        "type": "attribute",
        "attributes": ["shoulders"],
    },
    "identify_waist": {
        "type": "attribute",
        "attributes": ["waist"],
    },
    "identify_closure": {
        "type": "attribute",
        "attributes": ["closure"],
    },
    "identify_pockets": {
        "type": "attribute",
        "attributes": ["pockets"],
    },
    "identify_hem": {
        "type": "attribute",
        "attributes": ["hem"],
    },

    # Details
    "identify_detail": {
        "type": "details",
        "attributes": ["details"],
    },
    "identify_decoration": {
        "type": "details",
        "attributes": ["decoration"],
    },
    "identify_hardware": {
        "type": "details",
        "attributes": ["hardware"],
    },
    "identify_shape": {
        "type": "details",
        "attributes": ["shape"],
    },
    "identify_heel": {
        "type": "details",
        "attributes": ["heel"],
    },
    "identify_platform": {
        "type": "details",
        "attributes": ["platform"],
    },

    # Identity
    "identify_brand": {
        "type": "identity",
        "attributes": ["brand"],
    },
    "identify_model": {
        "type": "identity",
        "attributes": ["model"],
    },

    # Classification
    "classify_item": {
        "type": "classification",
        "attributes": ["name"],
    },
    "classify_category": {
        "type": "classification",
        "attributes": ["category"],
    },
    "match_item_to_category": {
        "type": "classification",
        "attributes": ["category"],
    },

    # Comparison
    "compare_items": {
        "type": "comparison",
        "attributes": [],
    },
    "compare_attribute": {
        "type": "comparison",
        "attributes": [],
    },
    "find_difference": {
        "type": "comparison",
        "attributes": [],
    },
    "find_common_attribute": {
        "type": "comparison",
        "attributes": [],
    },

    # Combination
    "find_item_by_attributes": {
        "type": "combination",
        "attributes": [],
    },
    "identify_complete_description": {
        "type": "combination",
        "attributes": [],
    },
    "match_item_attributes": {
        "type": "combination",
        "attributes": [],
    },

    # Application
    "choose_item_for_context": {
        "type": "application",
        "attributes": [],
    },
    "choose_combination": {
        "type": "application",
        "attributes": [],
    },
    "apply_knowledge": {
        "type": "application",
        "attributes": [],
    },

    # Explanation
    "explain_choice": {
        "type": "explanation",
        "attributes": [],
    },
}


# ============================================================
# Attribute extraction
# ============================================================

def get_attributes(item: dict) -> dict:
    return item.get("attributes", {}) or {}


def get_attribute_values(item: dict, attribute: str) -> list:
    attrs = get_attributes(item)

    if attribute not in attrs:
        return []

    value = attrs[attribute]

    if isinstance(value, dict):
        # Nested structures such as heel.
        return [value] if value else []

    return [
        value
        for value in as_list(value)
        if value not in ("", None, [], {})
    ]


def item_has_attribute(item: dict, attribute: str) -> bool:
    if attribute == "name":
        return bool(item.get("name"))

    if attribute == "category":
        return bool(item.get("category"))

    if attribute == "type":
        return bool(item.get("type"))

    return bool(get_attribute_values(item, attribute))


def item_attribute_values(item: dict, attribute: str) -> list:
    if attribute == "name":
        return [item["name"]] if item.get("name") else []

    if attribute == "category":
        return [item["category"]] if item.get("category") else []

    if attribute == "type":
        return [item["type"]] if item.get("type") else []

    return get_attribute_values(item, attribute)


# ============================================================
# Distractor pool
# ============================================================

def collect_attribute_values(items: list[dict], attribute: str) -> list:
    values = []

    for item in items:
        values.extend(item_attribute_values(item, attribute))

    return unique(values)


def flatten_display_value(value: Any) -> str:
    if isinstance(value, dict):
        parts = []

        for key, val in value.items():
            if isinstance(val, list):
                val = ", ".join(str(x) for x in val)

            if val not in ("", None, [], {}):
                parts.append(f"{key}: {val}")

        return "; ".join(parts)

    if isinstance(value, list):
        return ", ".join(str(x) for x in value)

    return str(value)


def make_options(
    correct_values: list,
    pool: list,
    count: int = 4,
) -> list[str]:
    correct = [
        flatten_display_value(v)
        for v in correct_values
    ]

    correct = unique(correct)

    distractors = [
        flatten_display_value(v)
        for v in pool
        if flatten_display_value(v) not in correct
    ]

    distractors = unique(distractors)

    random.shuffle(distractors)

    options = correct[:1] + distractors[: max(0, count - 1)]

    # If the source does not contain enough alternatives,
    # do not invent fake knowledge.
    options = unique(options)

    random.shuffle(options)

    return options


# ============================================================
# Difficulty
# ============================================================

def difficulty_sequence(plan: dict) -> list[int]:
    difficulty = plan.get("difficulty", {})

    result = []

    for level in sorted(difficulty.keys(), key=lambda x: int(x)):
        count = int(difficulty[level])

        for _ in range(max(0, count)):
            result.append(int(level))

    return result


def fallback_difficulty(index: int) -> int:
    if index < 3:
        return 1
    if index < 8:
        return 2
    if index < 14:
        return 3
    return 4


# ============================================================
# Exercise builders
# ============================================================

def build_identification_exercise(
    operation: str,
    item: dict,
    items: list[dict],
    difficulty: int,
) -> dict | None:

    config = OPERATIONS[operation]
    attribute = config["attributes"][0]

    values = item_attribute_values(item, attribute)

    if not values:
        return None

    correct = first_value(values)

    pool = collect_attribute_values(items, attribute)

    options = make_options([correct], pool)

    if len(options) < 2:
        return None

    name = item.get("name", "предмет")

    if operation == "identify_item":
        question = "Что изображено на фотографии?"

    elif operation == "identify_category":
        question = f"К какой категории относится {name}?"

    elif operation == "identify_type":
        question = f"Какой тип предмета представлен как {name}?"

    elif operation == "identify_color":
        question = f"Какого цвета {name}?"

    elif operation == "identify_material":
        question = f"Из какого материала выполнен {name}?"

    elif operation == "identify_pattern":
        question = f"Какой узор или рисунок указан для {name}?"

    elif operation == "identify_texture":
        question = f"Какая фактура указана для {name}?"

    elif operation == "identify_finish":
        question = f"Какая отделка указана для {name}?"

    elif operation == "identify_silhouette":
        question = f"Какой силуэт имеет {name}?"

    elif operation == "identify_fit":
        question = f"Какая посадка указана для {name}?"

    elif operation == "identify_length":
        question = f"Какая длина указана для {name}?"

    elif operation == "identify_neckline":
        question = f"Какой вырез указан для {name}?"

    elif operation == "identify_collar":
        question = f"Какой воротник у {name}?"

    elif operation == "identify_sleeves":
        question = f"Какие рукава указаны для {name}?"

    elif operation == "identify_shoulders":
        question = f"Какие особенности плеч указаны для {name}?"

    elif operation == "identify_waist":
        question = f"Какая особенность линии талии указана для {name}?"

    elif operation == "identify_closure":
        question = f"Какой способ застёжки указан для {name}?"

    elif operation == "identify_pockets":
        question = f"Какие карманы указаны для {name}?"

    elif operation == "identify_hem":
        question = f"Какая особенность низа указана для {name}?"

    elif operation == "identify_detail":
        question = f"Какая деталь указана у {name}?"

    elif operation == "identify_decoration":
        question = f"Какой декор указан у {name}?"

    elif operation == "identify_hardware":
        question = f"Какая фурнитура указана у {name}?"

    elif operation == "identify_shape":
        question = f"Какую форму имеет {name}?"

    elif operation == "identify_heel":
        question = f"Какая характеристика каблука указана у {name}?"

    elif operation == "identify_platform":
        question = f"Какая платформа указана у {name}?"

    elif operation == "identify_brand":
        question = f"Какой бренд указан для {name}?"

    elif operation == "identify_model":
        question = f"Какая модель указана для {name}?"

    else:
        return None

    return {
        "type": config["type"],
        "operation": operation,
        "target": {
            "item_id": item.get("item_id"),
            "attribute": attribute,
            "value": correct,
        },
        "question": question,
        "options": options,
        "correct_answer": flatten_display_value(correct),
        "difficulty": difficulty,
    }


# ============================================================
# Classification
# ============================================================

def build_classification_exercise(
    operation: str,
    item: dict,
    items: list[dict],
    difficulty: int,
) -> dict | None:

    if operation in {
        "classify_category",
        "match_item_to_category",
    }:
        correct = item.get("category")

        if not correct:
            return None

        pool = [
            x.get("category")
            for x in items
            if x.get("category")
        ]

        pool = unique(pool)
        options = make_options([correct], pool)

        if len(options) < 2:
            return None

        question = f"К какой категории относится {item.get('name', 'этот предмет')}?"

        return {
            "type": "classification",
            "operation": operation,
            "target": {
                "item_id": item.get("item_id"),
                "attribute": "category",
                "value": correct,
            },
            "question": question,
            "options": options,
            "correct_answer": correct,
            "difficulty": difficulty,
        }

    if operation == "classify_item":
        correct = item.get("name")

        if not correct:
            return None

        pool = [
            x.get("name")
            for x in items
            if x.get("name")
        ]

        options = make_options([correct], pool)

        if len(options) < 2:
            return None

        return {
            "type": "classification",
            "operation": operation,
            "target": {
                "item_id": item.get("item_id"),
                "attribute": "name",
                "value": correct,
            },
            "question": "Как называется этот предмет?",
            "options": options,
            "correct_answer": correct,
            "difficulty": difficulty,
        }

    return None


# ============================================================
# Combination
# ============================================================

def available_simple_attributes(item: dict) -> dict:
    attrs = {}

    for key in [
        "color",
        "material",
        "pattern",
        "texture",
        "finish",
        "silhouette",
        "fit",
        "length",
        "neckline",
        "collar",
        "sleeves",
        "shoulders",
        "waist",
        "closure",
        "pockets",
        "hem",
        "shape",
        "brand",
    ]:
        values = item_attribute_values(item, key)

        if values:
            attrs[key] = values

    return attrs


def build_combination_exercise(
    operation: str,
    item: dict,
    items: list[dict],
    difficulty: int,
) -> dict | None:

    attrs = available_simple_attributes(item)

    if len(attrs) < 2:
        return None

    # Select number of properties according to difficulty.
    if difficulty <= 1:
        needed = 2
    elif difficulty == 2:
        needed = 2
    elif difficulty == 3:
        needed = 3
    else:
        needed = min(4, len(attrs))

    selected_keys = list(attrs.keys())[:needed]

    selected = {
        key: first_value(attrs[key])
        for key in selected_keys
    }

    if operation == "find_item_by_attributes":
        lines = []

        for key, value in selected.items():
            lines.append(f"{key}: {flatten_display_value(value)}")

        question = (
            "Какой предмет соответствует следующим признакам?\n"
            + "\n".join(f"• {line}" for line in lines)
        )

        pool = [
            x.get("name")
            for x in items
            if x.get("name")
        ]

        options = make_options(
            [item.get("name")],
            pool,
        )

        if len(options) < 2:
            return None

        return {
            "type": "combination",
            "operation": operation,
            "target": {
                "item_id": item.get("item_id"),
                "attributes": selected,
            },
            "question": question,
            "options": options,
            "correct_answer": item.get("name"),
            "difficulty": difficulty,
        }

    if operation in {
        "identify_complete_description",
        "match_item_attributes",
    }:
        description_parts = [
            flatten_display_value(value)
            for value in selected.values()
        ]

        correct_text = (
            f"{item.get('name', 'Предмет')}: "
            + ", ".join(description_parts)
        )

        # Other items provide alternative descriptions.
        alternative_options = []

        for other in items:
            if other.get("item_id") == item.get("item_id"):
                continue

            other_attrs = available_simple_attributes(other)

            if not other_attrs:
                continue

            values = []
            for key in selected_keys:
                if key in other_attrs:
                    values.append(
                        flatten_display_value(
                            first_value(other_attrs[key])
                        )
                    )

            if values:
                alternative_options.append(
                    f"{other.get('name', 'Предмет')}: "
                    + ", ".join(values)
                )

        options = make_options(
            [correct_text],
            alternative_options,
        )

        if len(options) < 2:
            return None

        return {
            "type": "combination",
            "operation": operation,
            "target": {
                "item_id": item.get("item_id"),
                "attributes": selected,
            },
            "question": "Какое описание соответствует этому предмету?",
            "options": options,
            "correct_answer": correct_text,
            "difficulty": difficulty,
        }

    return None


# ============================================================
# Comparison
# ============================================================

def compatible_item_pairs(items: list[dict]) -> list[tuple[dict, dict]]:
    pairs = []

    for i in range(len(items)):
        for j in range(i + 1, len(items)):
            a = items[i]
            b = items[j]

            if a.get("item_id") == b.get("item_id"):
                continue

            pairs.append((a, b))

    return pairs


def common_attributes(a: dict, b: dict) -> list[str]:
    attrs_a = available_simple_attributes(a)
    attrs_b = available_simple_attributes(b)

    return [
        key
        for key in attrs_a
        if key in attrs_b
    ]


def build_comparison_exercise(
    operation: str,
    items: list[dict],
    difficulty: int,
) -> dict | None:

    pairs = compatible_item_pairs(items)

    if not pairs:
        return None

    random.shuffle(pairs)

    for a, b in pairs:
        shared = common_attributes(a, b)

        if not shared:
            continue

        attribute = random.choice(shared)

        a_value = first_value(
            available_simple_attributes(a)[attribute]
        )
        b_value = first_value(
            available_simple_attributes(b)[attribute]
        )

        a_name = a.get("name", "первый предмет")
        b_name = b.get("name", "второй предмет")

        if operation == "compare_attribute":
            question = (
                f"Чем отличаются {a_name} и {b_name} "
                f"по признаку «{attribute}»?"
            )

            correct = (
                f"{a_name}: {flatten_display_value(a_value)}; "
                f"{b_name}: {flatten_display_value(b_value)}"
            )

            options = [correct]

            for other_a, other_b in pairs:
                if (
                    other_a.get("item_id") == a.get("item_id")
                    and other_b.get("item_id") == b.get("item_id")
                ):
                    continue

                shared_other = common_attributes(other_a, other_b)

                if attribute not in shared_other:
                    continue

                va = first_value(
                    available_simple_attributes(other_a)[attribute]
                )
                vb = first_value(
                    available_simple_attributes(other_b)[attribute]
                )

                options.append(
                    f"{other_a.get('name')}: "
                    f"{flatten_display_value(va)}; "
                    f"{other_b.get('name')}: "
                    f"{flatten_display_value(vb)}"
                )

                if len(options) >= 4:
                    break

            options = unique(options)

            if len(options) < 2:
                continue

            return {
                "type": "comparison",
                "operation": operation,
                "target": {
                    "item_ids": [
                        a.get("item_id"),
                        b.get("item_id"),
                    ],
                    "attribute": attribute,
                },
                "question": question,
                "options": options,
                "correct_answer": correct,
                "difficulty": difficulty,
            }

        if operation == "find_difference":
            question = (
                f"Какое различие между {a_name} и {b_name} "
                f"указано в описании?"
            )

            correct = (
                f"{attribute}: "
                f"{flatten_display_value(a_value)} "
                f"vs "
                f"{flatten_display_value(b_value)}"
            )

            # Generate alternatives from other attributes.
            alternatives = []

            for other_attr in shared:
                if other_attr == attribute:
                    continue

                va = first_value(
                    available_simple_attributes(a)[other_attr]
                )
                vb = first_value(
                    available_simple_attributes(b)[other_attr]
                )

                alternatives.append(
                    f"{other_attr}: "
                    f"{flatten_display_value(va)} "
                    f"vs "
                    f"{flatten_display_value(vb)}"
                )

            options = make_options(
                [correct],
                alternatives,
            )

            if len(options) < 2:
                continue

            return {
                "type": "comparison",
                "operation": operation,
                "target": {
                    "item_ids": [
                        a.get("item_id"),
                        b.get("item_id"),
                    ],
                    "attribute": attribute,
                },
                "question": question,
                "options": options,
                "correct_answer": correct,
                "difficulty": difficulty,
            }

        if operation == "find_common_attribute":
            common_value = None

            for attr in shared:
                va = first_value(
                    available_simple_attributes(a)[attr]
                )
                vb = first_value(
                    available_simple_attributes(b)[attr]
                )

                if normalize_value(va) == normalize_value(vb):
                    common_value = (attr, va)
                    break

            if common_value is None:
                continue

            attr, value = common_value

            question = (
                f"Какой общий признак есть у {a_name} и {b_name}?"
            )

            correct = (
                f"{attr}: {flatten_display_value(value)}"
            )

            alternatives = []

            for attr_name in shared:
                va = first_value(
                    available_simple_attributes(a)[attr_name]
                )
                vb = first_value(
                    available_simple_attributes(b)[attr_name]
                )

                if normalize_value(va) != normalize_value(vb):
                    alternatives.append(
                        f"{attr_name}: "
                        f"{flatten_display_value(va)} / "
                        f"{flatten_display_value(vb)}"
                    )

            options = make_options(
                [correct],
                alternatives,
            )

            if len(options) < 2:
                continue

            return {
                "type": "comparison",
                "operation": operation,
                "target": {
                    "item_ids": [
                        a.get("item_id"),
                        b.get("item_id"),
                    ],
                    "attribute": attr,
                    "value": value,
                },
                "question": question,
                "options": options,
                "correct_answer": correct,
                "difficulty": difficulty,
            }

    return None


# ============================================================
# Generator
# ============================================================

def available_operations(items: list[dict]) -> dict[str, list[dict]]:
    result = {}

    for operation, config in OPERATIONS.items():
        candidates = []

        for item in items:
            if operation in {
                "compare_items",
                "compare_attribute",
                "find_difference",
                "find_common_attribute",
                "find_item_by_attributes",
                "identify_complete_description",
                "match_item_attributes",
                "choose_item_for_context",
                "choose_combination",
                "apply_knowledge",
                "explain_choice",
            }:
                candidates.append(item)
                continue

            required = config.get("attributes", [])

            if all(
                item_has_attribute(item, attribute)
                for attribute in required
            ):
                candidates.append(item)

        if candidates:
            result[operation] = candidates

    return result


def choose_item(candidates: list[dict]) -> dict:
    return random.choice(candidates)


def build_exercise(
    operation: str,
    candidates: list[dict],
    all_items: list[dict],
    difficulty: int,
) -> dict | None:

    if operation in {
        "identify_item",
        "identify_category",
        "identify_type",
        "identify_color",
        "identify_material",
        "identify_pattern",
        "identify_texture",
        "identify_finish",
        "identify_silhouette",
        "identify_fit",
        "identify_length",
        "identify_neckline",
        "identify_collar",
        "identify_sleeves",
        "identify_shoulders",
        "identify_waist",
        "identify_closure",
        "identify_pockets",
        "identify_hem",
        "identify_detail",
        "identify_decoration",
        "identify_hardware",
        "identify_shape",
        "identify_heel",
        "identify_platform",
        "identify_brand",
        "identify_model",
    }:
        item = choose_item(candidates)

        return build_identification_exercise(
            operation,
            item,
            all_items,
            difficulty,
        )

    if operation in {
        "classify_item",
        "classify_category",
        "match_item_to_category",
    }:
        item = choose_item(candidates)

        return build_classification_exercise(
            operation,
            item,
            all_items,
            difficulty,
        )

    if operation in {
        "find_item_by_attributes",
        "identify_complete_description",
        "match_item_attributes",
    }:
        item = choose_item(candidates)

        return build_combination_exercise(
            operation,
            item,
            all_items,
            difficulty,
        )

    if operation in {
        "compare_items",
        "compare_attribute",
        "find_difference",
        "find_common_attribute",
    }:
        return build_comparison_exercise(
            operation,
            all_items,
            difficulty,
        )

    # Application / explanation are intentionally not fabricated
    # from a pure factual description yet.
    return None


def generate_exercises(
    description: dict,
    plan: dict,
    seed: int | None = None,
) -> list[dict]:

    if seed is not None:
        random.seed(seed)

    if description.get("viewpoint") != "clothing":
        raise ValueError(
            "This generator currently supports viewpoint='clothing' only."
        )

    items = (
        description
        .get("description", {})
        .get("items", [])
    )

    if not items:
        raise ValueError(
            "Description contains no items."
        )

    operations_available = available_operations(items)

    requested = (
        plan
        .get("generation_plan", {})
        .get("operations", {})
    )

    constraints = (
        plan
        .get("generation_plan", {})
        .get("constraints", {})
    )

    max_per_operation = int(
        constraints.get("max_per_operation", 3)
    )

    min_different_operations = int(
        constraints.get("min_different_operations", 0)
    )

    allow_comparison = bool(
        constraints.get("allow_comparison", True)
    )

    allow_combination = bool(
        constraints.get("allow_combination", True)
    )

    # Filter requested operations by what the description actually supports.
    requested_operations = []

    for operation, count in requested.items():
        if operation == "auto":
            continue

        if operation not in OPERATIONS:
            continue

        if count <= 0:
            continue

        if operation not in operations_available:
            continue

        if operation in {
            "compare_items",
            "compare_attribute",
            "find_difference",
            "find_common_attribute",
        } and not allow_comparison:
            continue

        if operation in {
            "find_item_by_attributes",
            "identify_complete_description",
            "match_item_attributes",
        } and not allow_combination:
            continue

        requested_operations.append(
            (operation, min(int(count), max_per_operation))
        )

    # Auto operations.
    auto_count = int(requested.get("auto", 0))

    if auto_count > 0:
        candidates = list(operations_available.keys())

        if not allow_comparison:
            candidates = [
                op for op in candidates
                if op not in {
                    "compare_items",
                    "compare_attribute",
                    "find_difference",
                    "find_common_attribute",
                }
            ]

        if not allow_combination:
            candidates = [
                op for op in candidates
                if op not in {
                    "find_item_by_attributes",
                    "identify_complete_description",
                    "match_item_attributes",
                }
            ]

        existing = {
            operation
            for operation, _ in requested_operations
        }

        candidates = [
            op for op in candidates
            if op not in existing
        ]

        random.shuffle(candidates)

        for operation in candidates[:auto_count]:
            requested_operations.append(
                (operation, 1)
            )

    # Difficulty schedule.
    difficulty_levels = difficulty_sequence(
        plan.get("generation_plan", {})
    )

    if not difficulty_levels:
        target_count = int(
            plan.get("generation_plan", {})
            .get("target_count", 20)
        )

        difficulty_levels = [
            fallback_difficulty(i)
            for i in range(target_count)
        ]

    exercises = []
    operation_counts = {}

    # First pass: explicit operations.
    for operation, requested_count in requested_operations:
        candidates = operations_available.get(operation, [])

        if not candidates:
            continue

        attempts = 0
        created = 0

        while created < requested_count and attempts < requested_count * 5:
            attempts += 1

            difficulty = (
                difficulty_levels[
                    len(exercises) % len(difficulty_levels)
                ]
            )

            exercise = build_exercise(
                operation,
                candidates,
                items,
                difficulty,
            )

            if exercise is None:
                continue

            if operation_counts.get(operation, 0) >= max_per_operation:
                break

            exercise["exercise_id"] = (
                f"{description.get('photo_id')}-"
                f"{len(exercises) + 1:03d}"
            )

            exercise["photo_id"] = description.get("photo_id")
            exercise["viewpoint"] = "clothing"

            # Put fields into stable order.
            exercise = {
                "exercise_id": exercise["exercise_id"],
                "photo_id": exercise["photo_id"],
                "viewpoint": exercise["viewpoint"],
                "type": exercise["type"],
                "operation": exercise["operation"],
                "target": exercise["target"],
                "question": exercise["question"],
                "options": exercise["options"],
                "correct_answer": exercise["correct_answer"],
                "difficulty": exercise["difficulty"],
            }

            exercises.append(exercise)
            operation_counts[operation] = (
                operation_counts.get(operation, 0) + 1
            )

            created += 1

    # Second pass: fill with available operations if target_count
    # has not been reached.
    target_count = int(
        plan
        .get("generation_plan", {})
        .get("target_count", len(exercises))
    )

    all_available = list(operations_available.keys())
    random.shuffle(all_available)

    while len(exercises) < target_count:
        possible = [
            operation
            for operation in all_available
            if operation_counts.get(operation, 0) < max_per_operation
        ]

        if not possible:
            break

        operation = random.choice(possible)

        if operation in {
            "compare_items",
            "compare_attribute",
            "find_difference",
            "find_common_attribute",
        } and not allow_comparison:
            all_available.remove(operation)
            continue

        if operation in {
            "find_item_by_attributes",
            "identify_complete_description",
            "match_item_attributes",
        } and not allow_combination:
            all_available.remove(operation)
            continue

        difficulty = (
            difficulty_levels[
                len(exercises) % len(difficulty_levels)
            ]
        )

        exercise = build_exercise(
            operation,
            operations_available[operation],
            items,
            difficulty,
        )

        if exercise is None:
            all_available.remove(operation)
            continue

        exercise["exercise_id"] = (
            f"{description.get('photo_id')}-"
            f"{len(exercises) + 1:03d}"
        )

        exercise["photo_id"] = description.get("photo_id")
        exercise["viewpoint"] = "clothing"

        exercise = {
            "exercise_id": exercise["exercise_id"],
            "photo_id": exercise["photo_id"],
            "viewpoint": exercise["viewpoint"],
            "type": exercise["type"],
            "operation": exercise["operation"],
            "target": exercise["target"],
            "question": exercise["question"],
            "options": exercise["options"],
            "correct_answer": exercise["correct_answer"],
            "difficulty": exercise["difficulty"],
        }

        exercises.append(exercise)

        operation_counts[operation] = (
            operation_counts.get(operation, 0) + 1
        )

    # If requested, ensure diversity. We don't fabricate exercises.
    if (
        min_different_operations > 0
        and len(set(
            exercise["operation"]
            for exercise in exercises
        )) < min_different_operations
    ):
        print(
            "WARNING: Could not reach "
            f"min_different_operations={min_different_operations} "
            "with the available description data."
        )

    return exercises


# ============================================================
# CLI
# ============================================================

def parse_args():
    parser = argparse.ArgumentParser(
        description=(
            "Generate clothing exercises from a "
            "viewpoint-specific photo description."
        )
    )

    parser.add_argument(
        "--description",
        required=True,
        help="Path to clothing description JSON.",
    )

    parser.add_argument(
        "--plan",
        required=True,
        help="Path to generation plan JSON.",
    )

    parser.add_argument(
        "--output",
        required=True,
        help="Output exercises JSON.",
    )

    parser.add_argument(
        "--seed",
        type=int,
        default=42,
        help="Random seed.",
    )

    return parser.parse_args()


def main():
    args = parse_args()

    description_path = Path(args.description)
    plan_path = Path(args.plan)
    output_path = Path(args.output)

    description = load_json(description_path)
    plan = load_json(plan_path)

    exercises = generate_exercises(
        description=description,
        plan=plan,
        seed=args.seed,
    )

    save_json(
        output_path,
        exercises,
    )

    operations = {}

    for exercise in exercises:
        operation = exercise["operation"]
        operations[operation] = (
            operations.get(operation, 0) + 1
        )

    print()
    print("Generated exercises:", len(exercises))
    print("Operations:")

    for operation, count in sorted(operations.items()):
        print(f"  {operation}: {count}")

    print()
    print(f"Output: {output_path}")


if __name__ == "__main__":
    main()