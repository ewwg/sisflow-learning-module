# Policy Graph v15 — department-head replies to Owner

Policy v15 preserves all Policy v14 rules and adds an explicit `governance.report.submit` permission for each department-head role when the recipient is the `owner` agent. This closes the response path for requests initiated by Owner.

Peer-to-peer request and response rules from v14 remain unchanged. Department heads do not gain permission to submit reports to arbitrary participants. The added rules are restricted by both recipient kind (`agent`) and recipient role (`owner`).

Governance interactions permanently pin the Organization and Policy versions under which they were created. Consequently, the failed request created under Policy v14 remains evaluated under v14 even after Policy v15 is published. Do not reset or replay its dispatch row. After publishing and selecting Policy v15, create a new Owner-to-department request to verify the corrected reply path.
