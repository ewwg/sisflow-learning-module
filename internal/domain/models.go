package domain

import "time"

type Trainer struct {
	ID          string  `json:"id"`
	Version     string  `json:"version"`
	Title       string  `json:"title"`
	Description string  `json:"description,omitempty"`
	Locale      string  `json:"locale"`
	Stages      []Stage `json:"stages"`
}

type Stage struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Concept string `json:"concept,omitempty"`
	Tasks   []Task `json:"tasks"`
}

type Task struct {
	ID              string            `json:"id"`
	Type            string            `json:"type"`
	Prompt          string            `json:"prompt"`
	Teaching        string            `json:"teaching,omitempty"`
	Options         []Option          `json:"options,omitempty"`
	CorrectOptionID string            `json:"correct_option_id,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
}

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Session struct {
	ID             string    `json:"id"`
	TrainerID      string    `json:"trainer_id"`
	TrainerVersion string    `json:"trainer_version"`
	UserID         string    `json:"user_id"`
	ExternalRef    string    `json:"external_ref,omitempty"`
	Mode           string    `json:"mode"`
	Locale         string    `json:"locale"`
	CurrentStage   int       `json:"current_stage"`
	CurrentTask    int       `json:"current_task"`
	Status         string    `json:"status"`
	StartedAt      time.Time `json:"started_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Response struct {
	SessionID string `json:"session_id"`
	StageID   string `json:"stage_id"`
	TaskID    string `json:"task_id"`
	OptionID  string `json:"option_id,omitempty"`
	Text      string `json:"text,omitempty"`
	HintsUsed int    `json:"hints_used,omitempty"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
}

type Evaluation struct {
	Correct      bool              `json:"correct"`
	Result       string            `json:"result"`
	KnowledgeGap string            `json:"knowledge_gap,omitempty"`
	NextAction   string            `json:"next_action"`
	Score        int               `json:"score"`
	Details      map[string]string `json:"details,omitempty"`
}

type Event struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	Type      string    `json:"type"`
	StageID   string    `json:"stage_id,omitempty"`
	TaskID    string    `json:"task_id,omitempty"`
	Payload   any       `json:"payload,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Metric struct {
	SessionID  string    `json:"session_id"`
	Key        string    `json:"key"`
	Value      float64   `json:"value"`
	Unit       string    `json:"unit,omitempty"`
	Scope      string    `json:"scope"` // task, stage, session
	StageID    string    `json:"stage_id,omitempty"`
	TaskID     string    `json:"task_id,omitempty"`
	ComputedAt time.Time `json:"computed_at"`
}

type Progress struct {
	SessionID        string `json:"session_id"`
	Stage            int    `json:"stage"`
	TotalStages      int    `json:"total_stages"`
	CompletedTasks   int    `json:"completed_tasks"`
	CorrectAnswers   int    `json:"correct_answers"`
	RemediationCount int    `json:"remediation_count"`
	TransferDone     bool   `json:"transfer_done"`
	Status           string `json:"status"`
}
