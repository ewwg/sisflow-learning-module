from pathlib import Path
import hashlib

ROOT = Path.cwd()
TARGET = ROOT / 'internal' / 'ai' / 'governance_interactions.go'

old = '''\tattrs["recipient_id"] = recipient
\trequest := governance.GovernanceRegistryAuthorizationRequest{
\t\tActorID: actor, Process: process, Operation: command, Resource: interactionResource(process.ID), TargetID: recipient,
'''
new = '''\tattrs["recipient_id"] = recipient
\t// Generate the correlation ID before calling AuthorizationService so the
\t// exact same ID is used by Registry, the returned decision and the durable
\t// Governance parity/audit observation.
\trequestID := fmt.Sprintf("governance:%d:%d", time.Now().UTC().UnixNano(), governanceProcessAuthorizationSequence.Add(1))
\trequest := governance.GovernanceRegistryAuthorizationRequest{
\t\tActorID: actor, Process: process, Operation: command, Resource: interactionResource(process.ID), TargetID: recipient,
\t\tRequestID: requestID,
'''

text = TARGET.read_text(encoding='utf-8')
count = text.count(old)
if count != 1:
    raise SystemExit(f'Expected exactly one authorizeGovernanceInteraction anchor, found {count}; no files changed')

updated = text.replace(old, new, 1)
TARGET.write_text(updated, encoding='utf-8', newline='')
print(f'UPDATED {TARGET.relative_to(ROOT)} sha256={hashlib.sha256(TARGET.read_bytes()).hexdigest()}')
print('Processless interaction Registry request correlation ID fix applied.')
