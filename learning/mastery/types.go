// Package mastery implements the server-side Concept/Evidence mastery rules
// defined by SisFlow Content Contract v5.2/v5.3.
//
// It is intentionally a pure package: no database, HTTP, session, filesystem,
// or process dependencies. Inputs are treated as immutable and every
// transition returns a new state.
package mastery

const MaxLevel = 5

type SufficiencyPolicy struct {
	Window       int `json:"window"`
	MinSuccesses int `json:"min_successes"`
}

type EvidenceLevelDefinition struct {
	Level       int    `json:"level"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type EvidenceDefinition struct {
	ID          string                    `json:"id"`
	Title       string                    `json:"title"`
	Description string                    `json:"description"`
	Levels      []EvidenceLevelDefinition `json:"levels"`
	Sufficiency SufficiencyPolicy         `json:"sufficiency"`
}

type RequiredEvidence struct {
	EvidenceID              string `json:"evidence_id"`
	RequiredLevel           int    `json:"required_level"`
	RequiredStabilityChecks int    `json:"required_stability_checks"`
}

type MechanicCoverageRequirement struct {
	MechanicID       string `json:"mechanic_id"`
	MinValidAttempts int    `json:"min_valid_attempts"`
}

type ConceptDefinition struct {
	Version           string                        `json:"version"`
	Description       string                        `json:"description"`
	Evidence          []EvidenceDefinition          `json:"evidence"`
	RequiredEvidence  []RequiredEvidence            `json:"required_evidence"`
	SuitableMechanics []string                      `json:"suitable_mechanics"`
	RequiredMechanics []string                      `json:"required_mechanics,omitempty"`
	MechanicCoverage  []MechanicCoverageRequirement `json:"mechanic_coverage,omitempty"`
	Prerequisites     []string                      `json:"prerequisites,omitempty"`
	TransferRequired  bool                          `json:"transfer_required"`
}

type Concept struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Definition ConceptDefinition `json:"definition"`
}

type EvidenceObservation struct {
	ID            string `json:"id"`
	ConceptID     string `json:"concept_id"`
	EvidenceID    string `json:"evidence_id"`
	VariantID     string `json:"variant_id"`
	AttemptID     string `json:"attempt_id"`
	TargetLevel   int    `json:"target_level"`
	ObservedLevel int    `json:"observed_level"`
	Success       bool   `json:"success"`
	CreatedAt     string `json:"created_at"`
}

type EvidenceState struct {
	ConceptID             string                `json:"concept_id"`
	EvidenceID            string                `json:"evidence_id"`
	Status                string                `json:"status"`
	Level                 int                   `json:"level"`
	Observations          []EvidenceObservation `json:"observations"`
	ArchivedObservations  []EvidenceObservation `json:"archived_observations"`
	StabilityObservations []EvidenceObservation `json:"stability_observations"`
	UpdatedAt             string                `json:"updated_at"`
}

type ConceptState struct {
	ConceptID      string          `json:"concept_id"`
	Level          int             `json:"level"`
	ClosureStatus  string          `json:"closure_status"`
	EvidenceStates []EvidenceState `json:"evidence_states"`
	UpdatedAt      string          `json:"updated_at"`
}

// ClosureEvaluation mirrors the TypeScript mastery evaluator: closure is a
// separate gate and reports stable machine-readable blocker codes.
type ClosureEvaluation struct {
	Closed   bool     `json:"closed"`
	Blockers []string `json:"blockers"`
}

// Mechanic coverage is tracked independently from Evidence mastery.
type CoverageStatus string

const (
	CoverageUncovered  CoverageStatus = "UNCOVERED"
	CoverageDeveloping CoverageStatus = "DEVELOPING"
	CoverageCovered    CoverageStatus = "COVERED"
)

type ConceptMechanicState struct {
	ConceptID     string         `json:"concept_id"`
	MechanicID    string         `json:"mechanic_id"`
	Status        CoverageStatus `json:"status"`
	ValidAttempts int            `json:"valid_attempts"`
	UpdatedAt     string         `json:"updated_at"`
}

type ProgressionMode string

const (
	ProgressionReinforce ProgressionMode = "REINFORCE"
	ProgressionAdvance   ProgressionMode = "ADVANCE"
	ProgressionChallenge ProgressionMode = "CHALLENGE"
)

type ProgressionDecision struct {
	Mode         ProgressionMode `json:"mode"`
	CurrentLevel int             `json:"current_level"`
	TargetLevel  int             `json:"target_level"`
	Allowed      bool            `json:"allowed"`
	Reason       string          `json:"reason,omitempty"`
}
