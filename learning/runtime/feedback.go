package runtime

import "time"

// Feedback — сообщение от системы (или AI в будущем).
// Живёт отдельно от screen, передаётся в ответе API.
type Feedback struct {
	ID        string    `json:"id"`
	Severity  string    `json:"severity"` // info | warning | error | success
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}
