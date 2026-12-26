from pathlib import Path
import hashlib

ROOT = Path.cwd()
path = ROOT / "internal/ai/governance_process_authorization.go"
if not path.is_file():
    raise SystemExit("ERROR: run this script from the SisFlow repository root")
s = path.read_text(encoding="utf-8")

interaction_anchor = '''\tattrs := map[string]any{
\t\t"resource.matches.*":                  true,
\t\t"resource.matches.interaction.*":      true,
\t\t"resource.policy_graph.id":            ref.PolicyGraphID,
\t\t"resource.policy_graph.version":       ref.PolicyVersion,
\t\t"resource.organization_graph.id":      ref.OrganizationGraphID,
\t\t"resource.organization_graph.version": ref.OrganizationVersion,
\t\t"resource.target.kind":                targetKind,
\t}
'''
interaction_replacement = interaction_anchor + '''\t// This fact is derived only from the authenticated subject and the
\t// server-resolved target participant. Never accept it from request attributes.
\tattrs["resource.target.is_subject"] = ref.TargetID == subject.ID
'''
if s.count(interaction_anchor) != 1:
    raise SystemExit(f"ERROR: expected exactly one interaction resolver anchor, found {s.count(interaction_anchor)}")
s = s.replace(interaction_anchor, interaction_replacement, 1)

process_anchor = '''\tattributes := map[string]any{
\t\t"resource.matches.*":                  true,
\t\t"resource.process.graph_id":           process.GraphID,
\t\t"resource.policy_graph.id":            policyGraphID,
\t\t"resource.policy_graph.version":       policyVersion,
\t\t"resource.organization_graph.id":      process.OrganizationGraphID,
\t\t"resource.organization_graph.version": process.OrganizationVersion,
\t}
'''
process_replacement = process_anchor + '''\t// Default to false. The trusted resolver below sets true only when the
\t// persisted active target participant is the authenticated subject.
\tattributes["resource.target.is_subject"] = false
'''
if s.count(process_anchor) != 1:
    raise SystemExit(f"ERROR: expected exactly one process resolver anchor, found {s.count(process_anchor)}")
s = s.replace(process_anchor, process_replacement, 1)

same_subject_anchor = '''\t\tattributes["resource.target.kind"] = target.Kind
\t\tfor _, role := range org.Roles {
'''
same_subject_replacement = '''\t\tattributes["resource.target.kind"] = target.Kind
\t\tattributes["resource.target.is_subject"] = targetID == subject.ID
\t\tfor _, role := range org.Roles {
'''
if s.count(same_subject_anchor) != 1:
    raise SystemExit(f"ERROR: expected exactly one process target anchor, found {s.count(same_subject_anchor)}")
s = s.replace(same_subject_anchor, same_subject_replacement, 1)

path.write_text(s, encoding="utf-8", newline="")
print("OK: server-resolved resource.target.is_subject added to interaction and process resource resolvers")
print("Changed: internal/ai/governance_process_authorization.go")
print("SHA256:", hashlib.sha256(path.read_bytes()).hexdigest())
