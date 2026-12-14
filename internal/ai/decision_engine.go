package ai

import (
	"fmt"
	"strings"
)

// Decision is a bounded interpretation of response style and safety. It does
// not decide whether prior context may be retrieved or which sources are read.
type Decision struct {
	Intent       string `json:"intent"`
	ResponseMode string `json:"response_mode"`
	// Deprecated: retrieval is model-directed through search_user_context.
	// Kept in metadata for backward compatibility; it is never a retrieval gate.
	ContextNeeded bool `json:"context_needed,omitempty"`
	// Deprecated: source selection belongs to the model's tool arguments.
	SuggestedSources []string `json:"suggested_sources,omitempty"`
	ActionClass      string   `json:"action_class"`
	Reason           string   `json:"reason"`
	SafetyBoundaries []string `json:"safety_boundaries,omitempty"`
}

type DecisionInput struct {
	Role    RoleContext
	Message string
}

type DecisionEngine struct{}

func NewDecisionEngine() *DecisionEngine { return &DecisionEngine{} }

// Decide uses transparent, conservative request cues. It does not infer
// personality, mental state, motivation, or skill level from telemetry.
func (e *DecisionEngine) Decide(input DecisionInput) Decision {
	msg := strings.ToLower(strings.TrimSpace(input.Message))
	decision := Decision{Intent: "dialogue", ResponseMode: "dialogue", ActionClass: "read_only_or_no_action", Reason: "Обычный диалог; при необходимости дополнительный контекст запрашивается через общий инструмент."}
	// DecisionEngine classifies response style only. It never decides whether
	// the model may access prior context; every role receives the same shared
	// search_user_context tool and the LLM chooses when to call it.
	if containsAny(msg, "прогресс", "статист", "метрик", "телеметр", "истори", "сесси", "результат", "мои ответы", "ошиб", "активност", "уведомлен", "progress", "analytics", "telemetry", "history", "sessions", "notification") {
		decision.Intent = "analytics"
		decision.ResponseMode = "analysis"
		decision.Reason = "Запрос содержит признаки анализа активности или результатов SisFlow."
	} else if containsAny(msg, "научи", "объясни", "урок", "упражнен", "трениров", "практик", "проверь мой ответ", "обуч", "не понял", "не понимаю", "не получается", "не могу разобраться", "путаю", "путается", "трудно понять", "сложно понять", "давай разберём", "давай разберем", "lesson", "exercise", "teach") {
		decision.Intent = "learning"
		decision.ResponseMode = "mentoring"
		decision.Reason = "Запрос относится к обучению или практике."
	} else if containsAny(msg, "чувств", "пережива", "тревог", "тревож", "страшно", "стыд", "поддержи", "эмоци", "отношени", "feeling", "anxious") {
		decision.Intent = "reflection"
		decision.ResponseMode = "supportive_dialogue"
		decision.Reason = "Запрос содержит явный запрос на поддержку или рефлексию; это не является психологической оценкой пользователя."
	} else if containsAny(msg, "база знаний", "найди заметк", "найди материал", "документац", "спецификац", "knowledge base", "find note") {
		decision.Intent = "curation"
		decision.ResponseMode = "curation"
		decision.Reason = "Запрос предполагает поиск материалов или знаний SisFlow."
	} else if input.Role.ID == RoleOwner && containsAny(msg, "настройк", "конфиг", "архитектур", "систем", "бд", "базе данных", "миграц", "sql", "api", "код", "сервер") {
		decision.Intent = "owner_control"
		decision.ResponseMode = "owner_assistance"
		decision.Reason = "Владелец запрашивает системную или административную помощь."
	}
	if input.Role.ID == RolePsychologist {
		decision.SafetyBoundaries = append(decision.SafetyBoundaries, "не ставить диагнозы", "не делать клинических выводов", "отделять слова пользователя от интерпретаций")
	}
	if input.Role.ID == RoleOwner {
		decision.SafetyBoundaries = append(decision.SafetyBoundaries, "роль Owner имеет статус Superuser", "выполнять только реально подключённые действия", "любые изменения выполняются только через подключённые инструменты и проходят Governance Policy")
	}
	return decision
}

func (d Decision) SystemInstruction() string {
	var b strings.Builder
	fmt.Fprintf(&b, "РЕЖИМ ОТВЕТА (вспомогательная классификация): intent=%s; response_mode=%s; action_class=%s. Основание: %s. ", d.Intent, d.ResponseMode, d.ActionClass, d.Reason)
	b.WriteString("Эта классификация определяет только стиль и рамки ответа; она не выбирает источники данных и не управляет извлечением контекста. ")
	b.WriteString("Это решение не даёт разрешения на запись, удаление, изменение настроек или запуск действий. Не делай выводов о психологических свойствах, характере или устойчивых навыках пользователя на основании этой классификации.")
	if len(d.SafetyBoundaries) > 0 {
		b.WriteString(" Дополнительные ограничения роли: ")
		b.WriteString(strings.Join(d.SafetyBoundaries, "; "))
		b.WriteString(".")
	}
	return b.String()
}

func containsAny(s string, terms ...string) bool {
	for _, term := range terms {
		if strings.Contains(s, term) {
			return true
		}
	}
	return false
}
