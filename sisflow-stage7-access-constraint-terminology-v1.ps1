# SisFlow Stage 7 terminology correction.
# Run from the repository root. Changes only the Stage 7 access-constraint
# migration, its documentation, and the migration README entry.
$ErrorActionPreference = "Stop"

$files = @(
    "db/migrations/20261227_03_access_control_orders_foundation.sql",
    "docs/authorization/STAGE-7-USER-OPERATION-AUTHORIZATION.md",
    "db/migrations/README.md"
)

foreach ($path in $files) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Required Stage 7 file is missing: $path"
    }
}

$backupRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("sisflow-stage7-terminology-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $backupRoot | Out-Null

$utf8NoBom = [System.Text.UTF8Encoding]::new($false)

function Replace-Required([string]$text, [string]$old, [string]$new, [string]$file) {
    if (-not $text.Contains($old)) {
        throw "Expected terminology token not found in ${file}: $old"
    }
    return $text.Replace($old, $new)
}

foreach ($path in $files) {
    $fullPath = [System.IO.Path]::GetFullPath($path)
    $original = [System.IO.File]::ReadAllText($fullPath)
    $content = $original

    # Database identifiers: rename the domain entity and its dependent objects.
    $identifierMap = [ordered]@{
        "access_control_order_events" = "access_control_constraint_events"
        "access_control_order_rules" = "access_control_constraint_rules"
        "access_control_orders" = "access_control_constraints"
        "access_control_order_audit_event" = "access_control_constraint_audit_event"
        "access_control_order_rule_guard" = "access_control_constraint_rule_guard"
        "reject_access_control_order_delete" = "reject_access_control_constraint_delete"
        "access_control_orders_validate_supersedes" = "access_control_constraints_validate_supersedes"
        "access_control_orders_close_predecessor" = "access_control_constraints_close_predecessor"
        "access_control_orders_guard_insert" = "access_control_constraints_guard_insert"
        "access_control_orders_guard_update" = "access_control_constraints_guard_update"
        "trg_access_control_order_rules_guard" = "trg_access_control_constraint_rules_guard"
        "access_control_order_events_order_idx" = "access_control_constraint_events_constraint_idx"
        "access_control_order_rules_order_idx" = "access_control_constraint_rules_constraint_idx"
        "access_control_orders_one_active_replacement_idx" = "access_control_constraints_one_active_replacement_idx"
        "superseded_by_order_id" = "superseded_by_constraint_id"
        "supersedes_order_id" = "supersedes_constraint_id"
        "v_order_id" = "v_constraint_id"
        "order_id" = "constraint_id"
        "order_created" = "constraint_created"
        "order_activated" = "constraint_activated"
        "order_revoked" = "constraint_revoked"
        "order_superseded" = "constraint_superseded"
    }

    foreach ($old in $identifierMap.Keys) {
        if ($content.Contains($old)) {
            $content = $content.Replace($old, $identifierMap[$old])
        }
    }
    $content = $content.Replace("access_control_constraint_events_order_idx", "access_control_constraint_events_constraint_idx")
    $content = $content.Replace("access_control_constraint_rules_order_idx", "access_control_constraint_rules_constraint_idx")

    if ($path -like "db/migrations/20261227_03_*") {
        $textMap = [ordered]@{
            "individual user access-control orders" = "individual user access-control constraints"
            "access control order events" = "access control constraint events"
            "access control orders" = "access control constraints"
            "access control order" = "access control constraint"
            "draft order content" = "draft constraint content"
            "the order's subject" = "the constraint's subject"
            "between orders" = "between constraints"
            "replacement order" = "replacement constraint"
            "superseded order" = "superseded constraint"
            "superseding order" = "superseding constraint"
            "revoked order" = "revoked constraint"
            "order events" = "constraint events"
            "order rules" = "constraint rules"
            "orders must be inserted" = "constraints must be inserted"
            "order is immutable" = "constraint is immutable"
            "order is draft" = "constraint is draft"
            "order being superseded" = "constraint being superseded"
            "rules of an active or closed access control order" = "rules of an active or closed access control constraint"
            "Individual subject access-control orders" = "Individual subject access constraints"
            "audit events for access-control orders" = "audit events for access constraints"
        }
        foreach ($old in $textMap.Keys) {
            $content = $content.Replace($old, $textMap[$old])
        }
    }
    elseif ($path -like "docs/authorization/*") {
        $textMap = [ordered]@{
            "individual access orders" = "individual access constraints"
            "Access-control order register" = "Access-control constraint register"
            "The order register" = "The constraint register"
            "## Order semantics" = "## Constraint semantics"
            "An order is created" = "A constraint record is created"
            "the order's subject" = "the constraint's subject"
            "an active order" = "an active constraint"
            "active order" = "active constraint"
            "active allow-only order" = "active allow-only constraint"
            "every active allow-only order" = "every active allow-only constraint"
            "Orders and events" = "Constraints and events"
            "active order is effective" = "active constraint is effective"
            "allow-only orders" = "allow-only constraints"
            "at the order level" = "within one constraint"
            "An order with" = "A constraint with"
            "order creation" = "constraint creation"
            "order activation" = "constraint activation"
            "order revocation" = "constraint revocation"
            "order supersession" = "constraint supersession"
            "order events" = "constraint events"
            "order rules" = "constraint rules"
            "order register" = "constraint register"
            "order is read" = "constraint is read"
            "order is" = "constraint is"
            "order" = "constraint"
            "orders" = "constraints"
            "access_control_constraint_events" = "access_control_constraint_events"
            "Individual subject access-control orders" = "Individual subject access constraints"
            "audit events for access-control orders" = "audit events for access constraints"
        }
        foreach ($old in $textMap.Keys) {
            if ($old -in @("order", "orders")) { continue }
            $content = $content.Replace($old, $textMap[$old])
        }

        # Replace remaining entity uses, while retaining the heading "Integration order".
        $content = [regex]::Replace($content, "(?im)^(?!## Integration order$)(.*)$", {
            param($m)
            $line = $m.Groups[1].Value
            $line = [regex]::Replace($line, "\borders\b", "constraints", "IgnoreCase")
            $line = [regex]::Replace($line, "\border\b", "constraint", "IgnoreCase")
            return $line
        })

        $terminology = @"
## Terminology boundary

This register stores individual access constraints in `access_control_constraints`, with child rules in `access_control_constraint_rules` and append-only events in `access_control_constraint_events`. It is neither `governance_directives` (management directives) nor `governance_assignments` (executable assignments). Directives and assignments retain their existing entities, relationships, workflows, and audit history. This Stage 7 model neither creates nor modifies either of them.

"@
        if (-not $content.Contains("## Terminology boundary")) {
            $content = $content.Replace("## Authority boundaries", $terminology + "## Authority boundaries")
        }
    }
    else {
        $content = $content.Replace("individual access orders", "individual access constraints")
        $content = $content.Replace("individual user access orders", "individual user access constraints")
        $content = $content.Replace("user access orders", "user access constraints")
        $content = $content.Replace("access-control orders", "access-control constraints")
        $content = $content.Replace("access orders", "access constraints")
        $content = $content.Replace("20261227_03_access_control_orders_foundation.sql", "20261227_03_access_control_constraints_foundation.sql")
    }

    if ($content -ne $original) {
        $backupPath = Join-Path $backupRoot ($path -replace "[\\/]", "__")
        [System.IO.File]::WriteAllText($backupPath, $original, $utf8NoBom)
        [System.IO.File]::WriteAllText($fullPath, $content, $utf8NoBom)
    }
}

$oldMigration = "db/migrations/20261227_03_access_control_orders_foundation.sql"
$newMigration = "db/migrations/20261227_03_access_control_constraints_foundation.sql"
if (Test-Path -LiteralPath $oldMigration) {
    if (Test-Path -LiteralPath $newMigration) {
        throw "The renamed Stage 7 migration already exists: $newMigration"
    }
    Move-Item -LiteralPath $oldMigration -Destination $newMigration
}

Write-Host "Stage 7 terminology correction applied."
Write-Host "Backups: $backupRoot"
Write-Host "Changed files:"
git status --short

# Guard against the old database entity names remaining in the Stage 7 files.
$checkFiles = @($newMigration, "db/migrations/README.md", "docs/authorization/STAGE-7-USER-OPERATION-AUTHORIZATION.md")
$joined = ($checkFiles | ForEach-Object { [System.IO.File]::ReadAllText([System.IO.Path]::GetFullPath($_)) }) -join "`n"
$forbidden = @(
    "public.access_control_orders",
    "public.access_control_order_rules",
    "public.access_control_order_events",
    "access_control_orders",
    "access_control_order_rules",
    "access_control_order_events",
    "supersedes_order_id",
    "superseded_by_order_id",
    "20261227_03_access_control_orders_foundation.sql"
)
foreach ($token in $forbidden) {
    if ($joined.Contains($token)) {
        throw "Old Stage 7 entity identifier remains: $token"
    }
}
if (-not $joined.Contains("governance_directives") -or -not $joined.Contains("governance_assignments")) {
    throw "The terminology boundary must explicitly preserve governance_directives and governance_assignments."
}
