package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/sisflow/learning-module/internal/ai"
	"github.com/sisflow/learning-module/internal/governance"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
	"github.com/sisflow/learning-module/notifications"
)

// //////////
type AdminDocFolder struct {
	Path  string `json:"path"`
	Group string `json:"group"`
}

type AdminDocFile struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Group       string `json:"group"`
}

type AdminDocGroup struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Order int    `json:"order"`
}

type AdminDocsConfig struct {
	Groups  []AdminDocGroup  `json:"groups"`
	Folders []AdminDocFolder `json:"folders"`
	Files   []AdminDocFile   `json:"files"`
}

// ////
type AISettings struct {
	Enabled bool `json:"enabled"`
}

type LoggingConfig struct {
	Level string `json:"level"`
	File  string `json:"file"`
}

type Config struct {
	Addr         string `json:"addr"`
	DatabaseURL  string `json:"database_url"`
	ExtractedDir string `json:"extracted_dir"`

	CoursesDir     string `json:"courses_dir"`
	CoursesIndex   string `json:"courses_index"`
	RegistryPath   string `json:"registry"`
	Glossary       string `json:"glossary"`
	ConceptIndex   string `json:"concept_index"`
	CourseTemplate string `json:"course_template"`

	ScreensDir   string `json:"screens_dir"`
	ContentDir   string `json:"content_dir"`
	ExercisesDir string `json:"exercises_dir"`
	StaticDir    string `json:"static_dir"`

	AdminDocs     AdminDocsConfig           `json:"admin_docs"`
	Notifications notifications.Config      `json:"notifications"`
	AI            AISettings                `json:"ai"`
	Governance    governance.GraphSelection `json:"governance"`
	Logging       LoggingConfig             `json:"logging"`
	LLM           ai.Config                 `json:"llm"`

	Registry learningruntime.Registry         `json:"-"`
	Index    *learningruntime.CourseIndex     `json:"-"`
	Store    *learningruntime.FileCourseStore `json:"-"`
}

func Default() Config {
	return Config{
		Addr:           ":8080",
		RegistryPath:   "./learning/registry.json",
		CoursesIndex:   "./learning/courses.index.json",
		CoursesDir:     "./learning/courses",
		Glossary:       "./learning/glossary.json",
		ConceptIndex:   "./learning/concept-index.json",
		CourseTemplate: "./learning/templates/course-template.json",
		ScreensDir:     "./learning/screens",
		ContentDir:     "./learning/content",
		ExercisesDir:   "./learning/exercises",
		StaticDir:      "./learning/static",
		ExtractedDir:   "C:/Go/sisflow-learning-module-v2/EXTRACTED",
		Logging:        LoggingConfig{Level: "info", File: "./data/sisflow.log"},
		LLM:            ai.DefaultConfig(),
		Governance: governance.GraphSelection{
			Organization: governance.GraphReference{GraphID: "sisflow-organization", Version: 10},
			Policy:       governance.GraphReference{GraphID: "sisflow-ai-governance-policy", Version: 24},
			Workflow:     governance.GraphReference{GraphID: "management-assignment-lifecycle", Version: 4},
		},
		Notifications: notifications.Config{
			Policy: notifications.PolicyConfig{
				Mode:     "fallback",
				Channels: []notifications.Channel{notifications.ChannelInApp},
				Rules: []notifications.NotificationRule{{
					ID:         "governance-user-assignment-created",
					Enabled:    true,
					EventTypes: []string{notifications.EventGovernanceUserAssignmentCreated},
					Conditions: []notifications.RuleCondition{{Field: "assignee_type", Operator: "eq", Value: "user"}},
					Type:       "info",
					Title:      "Новое назначение",
					Body:       "Вам назначено новое задание: {{.title}}",
				},
					{ID: "governance-request-received", Enabled: true, EventTypes: []string{"governance_request_received"}, Type: "info", Title: "Новый межведомственный запрос", Body: "Вам направлен запрос: {{.title}}. Срок ответа: {{.due_at}}."},
					{ID: "governance-request-reviewed", Enabled: true, EventTypes: []string{"governance_request_reviewed"}, Type: "info", Title: "Запрос принят в работу", Body: "Ваш запрос рассматривается: {{.title}}."},
					{ID: "governance-request-answered", Enabled: true, EventTypes: []string{"governance_request_answered"}, Type: "info", Title: "Получен ответ на запрос", Body: "Получен ответ на ваш запрос: {{.title}}."},
					{ID: "governance-request-declined", Enabled: true, EventTypes: []string{"governance_request_declined"}, Type: "warning", Title: "Запрос отклонён с обоснованием", Body: "Получен мотивированный отказ по запросу: {{.title}}."},
					{ID: "governance-request-overdue", Enabled: true, EventTypes: []string{"governance_request_overdue"}, Type: "warning", Title: "Просрочен межведомственный запрос", Body: "Срок ответа на запрос истёк: {{.title}}."},
					{ID: "governance-request-escalated", Enabled: true, EventTypes: []string{"governance_request_escalated"}, Type: "warning", Title: "Запрос передан Owner", Body: "Просроченный запрос передан Owner: {{.title}}."},
					{ID: "governance-request-closed", Enabled: true, EventTypes: []string{"governance_request_closed"}, Type: "info", Title: "Межведомственный запрос закрыт", Body: "Запрос закрыт: {{.title}}."},
				},
			},
		},
	}
}

func Load() (Config, error) {
	cfg := Default()

	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		if _, err := os.Stat("./config.json"); err == nil {
			path = "./config.json"
		}
	}

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("read config %q: %w", path, err)
		}
		// PowerShell 5 writes UTF-8 with a BOM for Set-Content -Encoding UTF8.
		// Accept that common config-file encoding without changing the file contents.
		data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
		if err := json.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("decode config %q: %w", path, err)
		}
	}

	// ENV overrides.
	if v := os.Getenv("ADDR"); v != "" {
		cfg.Addr = v
	}
	if v := os.Getenv("REGISTRY_PATH"); v != "" {
		cfg.RegistryPath = v
	}
	if v := os.Getenv("COURSES_INDEX"); v != "" {
		cfg.CoursesIndex = v
	}
	if v := os.Getenv("DATABASE_URL"); v != "" {
		cfg.DatabaseURL = v
	}
	if v := os.Getenv("EXTRACTED_DIR"); v != "" {
		cfg.ExtractedDir = v
	}

	// AI settings are configured in config.json; environment variables override
	// them for deployment secrets and emergency/runtime overrides.
	if v := strings.TrimSpace(os.Getenv("AI_ENABLED")); v != "" {
		if parsed, parseErr := strconv.ParseBool(v); parseErr == nil {
			cfg.AI.Enabled = parsed
		}
	}
	catalogConfigured := len(cfg.LLM.Catalog.Providers) > 0 || len(cfg.LLM.Catalog.Models) > 0 ||
		len(cfg.LLM.Catalog.RoleAssignments) > 0 || strings.TrimSpace(cfg.LLM.Catalog.EmbeddingModelID) != ""
	if !catalogConfigured {
		if v := strings.TrimSpace(os.Getenv("LLM_PROVIDER")); v != "" {
			cfg.LLM.Provider = v
		} else if v := strings.TrimSpace(os.Getenv("AI_PROVIDER")); v != "" {
			cfg.LLM.Provider = v
		}
		if v := strings.TrimSpace(os.Getenv("LLM_BASE_URL")); v != "" {
			cfg.LLM.BaseURL = v
		} else if v := strings.TrimSpace(os.Getenv("AI_BASE_URL")); v != "" {
			cfg.LLM.BaseURL = v
		}
		if v := strings.TrimSpace(os.Getenv("LLM_MODEL")); v != "" {
			cfg.LLM.Models = []string{v}
		} else if v := strings.TrimSpace(os.Getenv("AI_MODEL")); v != "" {
			cfg.LLM.Models = []string{v}
		}
		if v := strings.TrimSpace(os.Getenv("LLM_MODELS")); v != "" {
			models := strings.Split(v, ",")
			cfg.LLM.Models = cfg.LLM.Models[:0]
			for _, model := range models {
				if model = strings.TrimSpace(model); model != "" {
					cfg.LLM.Models = append(cfg.LLM.Models, model)
				}
			}
		}
		if v := strings.TrimSpace(os.Getenv("LLM_TEMPERATURE")); v != "" {
			if parsed, parseErr := strconv.ParseFloat(v, 64); parseErr == nil && parsed >= 0 && parsed <= 2 {
				cfg.LLM.Temperature = parsed
			}
		}
		if v := strings.TrimSpace(os.Getenv("LLM_MAX_TOKENS")); v != "" {
			if parsed, parseErr := strconv.Atoi(v); parseErr == nil && parsed > 0 {
				cfg.LLM.MaxOutputTokens = parsed
			}
		} else if v := strings.TrimSpace(os.Getenv("AI_MAX_OUTPUT_TOKENS")); v != "" {
			if parsed, parseErr := strconv.Atoi(v); parseErr == nil && parsed > 0 {
				cfg.LLM.MaxOutputTokens = parsed
			}
		}
		if v := strings.TrimSpace(os.Getenv("LLM_TIMEOUT_SECONDS")); v != "" {
			if parsed, parseErr := strconv.Atoi(v); parseErr == nil && parsed > 0 {
				cfg.LLM.TimeoutSeconds = parsed
			}
		} else if v := strings.TrimSpace(os.Getenv("AI_TIMEOUT_SECONDS")); v != "" {
			if parsed, parseErr := strconv.Atoi(v); parseErr == nil && parsed > 0 {
				cfg.LLM.TimeoutSeconds = parsed
			}
		}
		if v := strings.TrimSpace(os.Getenv("LLM_PROXY")); v != "" {
			cfg.LLM.Proxy = v
		}
		if v := strings.TrimSpace(os.Getenv("LLM_EMBEDDING_MODEL")); v != "" {
			cfg.LLM.EmbeddingModel = v
		}
	}
	if v := strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY")); v != "" {
		cfg.LLM.APIKey = v
	}
	if v := strings.TrimSpace(os.Getenv("LLM_API_KEY")); v != "" {
		cfg.LLM.APIKey = v
	}
	if v := strings.TrimSpace(os.Getenv("LOG_LEVEL")); v != "" {
		cfg.Logging.Level = v
	}
	if v := strings.TrimSpace(os.Getenv("LOG_FILE")); v != "" {
		cfg.Logging.File = v
	}
	cfg.LLM.Enabled = cfg.AI.Enabled
	if cfg.LLM.APIKey == "" {
		cfg.LLM.APIKey = strings.TrimSpace(os.Getenv("AI_API_KEY"))
	}

	if err := cfg.Governance.Validate(); err != nil {
		return Config{}, fmt.Errorf("invalid Governance graph selection: %w", err)
	}

	// ─── Registry ─────────────────────────────────────

	regData, err := os.ReadFile(cfg.RegistryPath)
	if err != nil {
		return Config{}, fmt.Errorf("read registry %q: %w", cfg.RegistryPath, err)
	}
	registry, err := learningruntime.LoadRegistry(regData)
	if err != nil {
		return Config{}, fmt.Errorf("load registry %q: %w", cfg.RegistryPath, err)
	}
	cfg.Registry = registry

	// ─── Courses index ────────────────────────────────

	idx, err := learningruntime.LoadCourseIndex(cfg.CoursesIndex)
	if err != nil {
		return Config{}, fmt.Errorf("load courses index: %w", err)
	}
	cfg.Index = idx

	// ─── Store ────────────────────────────────────────

	cfg.Store = learningruntime.NewFileCourseStore(idx)
	ensureGovernanceRequestNotificationRules(&cfg.Notifications.Policy)

	return cfg, nil
}

// ensureGovernanceRequestNotificationRules keeps the built-in request lifecycle
// notifications available when config.json supplies a custom notification policy.
// An explicitly configured rule (including disabled) always takes precedence.
func ensureGovernanceRequestNotificationRules(policy *notifications.PolicyConfig) {
	if policy == nil {
		return
	}
	defaults := Default().Notifications.Policy.Rules
	known := make(map[string]struct{}, len(policy.Rules))
	for _, rule := range policy.Rules {
		known[rule.ID] = struct{}{}
	}
	for _, rule := range defaults {
		if !strings.HasPrefix(rule.ID, "governance-request-") {
			continue
		}
		if _, exists := known[rule.ID]; exists {
			continue
		}
		policy.Rules = append(policy.Rules, rule)
	}
}
