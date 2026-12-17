package governance

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
)

type dispatchAIAssignee struct {
	AssignmentID        string
	ParticipantID       string
	OrganizationID      string
	OrganizationVersion int
	DispatchStatus      string
	Started             bool
}

// discoverAIAssignees discovers recipients from queued assignments and
// their immutable Organization Graph snapshots. Only active agent participants
// with an active role assignment are eligible; human participants such as sissy
// remain on their explicitly registered Learning Runtime executor.
func (e *DispatchEngine) discoverAIAssignees(ctx context.Context) ([]string, error) {
	rows, err := e.DB.QueryContext(ctx, `
SELECT DISTINCT a.id::text, a.assigned_to, p.organization_graph_id,
       p.organization_version, q.status, (a.started_at IS NOT NULL)
FROM public.governance_assignment_dispatch q
JOIN public.governance_assignments a ON a.id=q.assignment_id
JOIN public.governance_process_instances p ON p.id=a.process_id
WHERE q.status IN ('awaiting_user','pending','processing')
  AND q.available_at<=now()
  AND (q.locked_until IS NULL OR q.locked_until<now())
  AND a.status IN ('assigned','accepted')
  AND COALESCE(p.organization_graph_id,'')<>''
  AND COALESCE(p.organization_version,0)>0
ORDER BY a.assigned_to, p.organization_graph_id, p.organization_version, a.id::text`)
	if err != nil {
		return nil, fmt.Errorf("discover Governance AI assignment recipients: %w", err)
	}
	defer rows.Close()

	candidates := make([]dispatchAIAssignee, 0)
	for rows.Next() {
		var candidate dispatchAIAssignee
		if err := rows.Scan(&candidate.AssignmentID, &candidate.ParticipantID, &candidate.OrganizationID, &candidate.OrganizationVersion, &candidate.DispatchStatus, &candidate.Started); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	eligible := make(map[string]struct{})
	type graphKey struct {
		id      string
		version int
	}
	graphCache := make(map[graphKey]OrganizationGraph)
	graphStatus := make(map[graphKey]bool)
	for _, candidate := range candidates {
		key := graphKey{candidate.OrganizationID, candidate.OrganizationVersion}
		org, loaded := graphCache[key]
		if !loaded && !graphStatus[key] {
			doc, status, loadErr := e.Store.Get(ctx, GraphOrganization, key.id, key.version)
			if loadErr != nil {
				return nil, fmt.Errorf("load Organization Graph %s@v%d for Dispatch discovery: %w", key.id, key.version, loadErr)
			}
			if status == "published" {
				if decodeErr := json.Unmarshal(doc.Definition, &org); decodeErr != nil {
					return nil, fmt.Errorf("decode Organization Graph %s@v%d: %w", key.id, key.version, decodeErr)
				}
				graphCache[key] = org
			}
			graphStatus[key] = true
		}
		if _, ok := graphCache[key]; !ok {
			continue
		}
		resource := "assignment." + candidate.AssignmentID
		if !isActiveAIAssignee(org, candidate.ParticipantID, resource) {
			log.Printf("[Governance][dispatch] AI assignment not eligible assignment_id=%q participant_id=%q organization=%q version=%d reason=%q", candidate.AssignmentID, candidate.ParticipantID, candidate.OrganizationID, candidate.OrganizationVersion, "inactive_agent_or_role_assignment_mismatch")
			continue
		}
		log.Printf("[Governance][dispatch] AI assignment discovered assignment_id=%q participant_id=%q dispatch_status=%q started=%t organization=%q version=%d", candidate.AssignmentID, candidate.ParticipantID, candidate.DispatchStatus, candidate.Started, candidate.OrganizationID, candidate.OrganizationVersion)
		if !candidate.Started {
			if !assignmentDispatchCanStart(candidate.DispatchStatus) {
				continue
			}
			// AI participants acknowledge and start their own assignments through
			// the same pinned Governance Policy checks as every other participant.
			if _, startErr := e.Store.AcknowledgeAssignment(ctx, candidate.AssignmentID, candidate.ParticipantID, candidate.ParticipantID); startErr != nil {
				log.Printf("[Governance][dispatch] AI assignment %s was not acknowledged for %s: %v", candidate.AssignmentID, candidate.ParticipantID, startErr)
				continue
			}
			log.Printf("[Governance][dispatch] AI assignment acknowledged assignment_id=%q participant_id=%q", candidate.AssignmentID, candidate.ParticipantID)
			if _, startErr := e.Store.StartAssignment(ctx, candidate.AssignmentID, candidate.ParticipantID, candidate.ParticipantID); startErr != nil {
				log.Printf("[Governance][dispatch] AI assignment %s was not started for %s: %v", candidate.AssignmentID, candidate.ParticipantID, startErr)
				continue
			}
			log.Printf("[Governance][dispatch] AI assignment started assignment_id=%q participant_id=%q", candidate.AssignmentID, candidate.ParticipantID)
		}
		eligible[candidate.ParticipantID] = struct{}{}
	}
	ids := make([]string, 0, len(eligible))
	for id := range eligible {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(candidates) > 0 {
		log.Printf("[Governance][dispatch] AI discovery completed candidates=%d eligible_participants=%d participants=%q", len(candidates), len(ids), ids)
	}
	return ids, nil
}

func isActiveAIAssignee(org OrganizationGraph, participantID, resource string) bool {
	activeAgent := false
	for _, participant := range org.Participants {
		if participant.ID == participantID && participant.Kind == "agent" && participant.Status == "active" {
			activeAgent = true
			break
		}
	}
	if !activeAgent {
		return false
	}
	roleIDs := make(map[string]bool, len(org.Roles))
	for _, role := range org.Roles {
		roleIDs[role.ID] = true
	}
	activeRoles := 0
	for _, assignment := range org.RoleAssignments {
		if assignment.ParticipantID != participantID || assignment.Status != "active" || !roleIDs[assignment.RoleID] {
			continue
		}
		if assignment.Scope != "" && !resourceMatches(assignment.Scope, resource) {
			continue
		}
		activeRoles++
	}
	return activeRoles == 1
}

// compactParticipantIDs removes duplicate IDs after merging explicitly registered
// executors with participants discovered from Governance assignments.
func compactParticipantIDs(ids []string) []string {
	if len(ids) < 2 {
		return ids
	}
	out := ids[:1]
	for _, id := range ids[1:] {
		if id != out[len(out)-1] {
			out = append(out, id)
		}
	}
	return out
}
