from pathlib import Path

ROOT = Path(__file__).resolve().parent
TARGET = ROOT / "internal" / "ai" / "governance_authorization_negative_postgres_e2e_test.go"

if not TARGET.is_file():
    raise SystemExit(
        "Файл не найден. Поместите скрипт в корень репозитория "
        "sisflow-learning-module и запустите повторно."
    )

src = TARGET.read_text(encoding="utf-8")
old_comment = "// Shadow Mode remains observational: this test does not switch Enforcement."
new_comment = "\n".join([
    "// Enforcement Mode is active for participant-facing Governance operations:",
    "// Registry denial is authoritative, while parity observations retain the",
    "// independently evaluated legacy outcome for comparison.",
])
old_assertion = """if deniedErr == nil || !strings.Contains(deniedErr.Error(), "analysis decision denied:") {
		t.Fatalf("Trainer analysis.decide must be explicitly denied by legacy policy, got %v", deniedErr)
	}"""
new_assertion = """if deniedErr == nil || !strings.Contains(deniedErr.Error(), "Governance Registry denied operation:") {
		t.Fatalf("Trainer analysis.decide must be denied by Governance Registry Enforcement, got %v", deniedErr)
	}"""

if src.count(old_comment) != 1:
    raise SystemExit(
        f"Ожидался ровно один комментарий Shadow Mode, найдено: {src.count(old_comment)}. Файл не изменён."
    )
if src.count(old_assertion) != 1:
    raise SystemExit(
        f"Ожидалась ровно одна старая проверка deniedErr, найдено: {src.count(old_assertion)}. Файл не изменён."
    )

updated = src.replace(old_comment, new_comment, 1)
updated = updated.replace(old_assertion, new_assertion, 1)

required = [
    "legacyOutcome != governance.GovernanceAuthorizationNotAllowed",
    "registryOutcome != governance.GovernanceAuthorizationNotAllowed",
    "parityStatus != governance.GovernanceParityMatch",
    "!registryAuditID.Valid",
]
missing = [item for item in required if item not in updated]
if missing:
    raise SystemExit(f"Не найдены обязательные parity-проверки: {missing}. Файл не изменён.")

TARGET.write_text(updated, encoding="utf-8", newline="\n")
print("Stage 6.6 negative E2E expectation updated.")
print(f"Changed: {TARGET.relative_to(ROOT)}")
print("Preserved assertions: legacy not_allowed, Registry not_allowed, parity match, durable audit.")
