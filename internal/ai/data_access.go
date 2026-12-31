package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/knowledge"
)

const (
	DataConfidenceRecorded = "recorded"
	DataConfidenceDerived  = "derived"
	DataConfidenceInferred = "inferred"
	maxDataAccessLimit     = 200
)

// DataSource describes a read-only SisFlow source available to the AI core.
// Availability is explicit: an unimplemented source is never silently queried.
type DataSource struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Subsystem    string   `json:"subsystem"`
	Storage      string   `json:"storage"`
	Filters      []string `json:"supported_filters"`
	DataClass    string   `json:"data_class"`
	Availability string   `json:"availability"`
	MaxBatchSize int      `json:"max_batch_size"`
	Description  string   `json:"description,omitempty"`
}

// DataReadRequest is the stable, provider-neutral read contract for the AI
// Orchestrator. User identity is supplied by the server, not by an LLM/client.
type DataReadRequest struct {
	SourceID string
	// RoleID is resolved by the server-side Orchestrator. It is never accepted
	// from model-generated tool arguments.
	RoleID     string
	SessionID  string
	CourseID   string
	ExerciseID string
	ConceptID  string
	Query      string
	// QueryEmbedding and EmbeddingModel are supplied by the server, never by
	// the model-generated read plan. They enable hybrid retrieval for sources
	// that support vector search while retaining lexical fallback.
	QueryEmbedding        []float64
	EmbeddingModel        string
	CurrentConversationID string
	CurrentHistoryFloorID int64
	EventType             string
	From                  *time.Time
	To                    *time.Time
	Limit                 int
	Offset                int
}

type ContextEvidence struct {
	SourceID         string          `json:"source_id"`
	RecordID         string          `json:"record_id"`
	SessionID        string          `json:"session_id,omitempty"`
	EventType        string          `json:"event_type,omitempty"`
	ObservedAt       *time.Time      `json:"observed_at,omitempty"`
	Value            json.RawMessage `json:"value"`
	ConfidenceKind   string          `json:"confidence_kind"`
	DataQualityFlags []string        `json:"data_quality_flags,omitempty"`
}

type DataReadResult struct {
	SourceID    string            `json:"source_id"`
	Records     []ContextEvidence `json:"records"`
	Limit       int               `json:"limit"`
	Offset      int               `json:"offset"`
	Partial     bool              `json:"partial"`
	Warnings    []string          `json:"warnings,omitempty"`
	RetrievedAt time.Time         `json:"retrieved_at"`
}

var ErrDataSourceUnavailable = errors.New("AI data source is unavailable")
var ErrUnknownDataSource = errors.New("unknown AI data source")

// DataAccess is the single read-only gateway for source retrieval. It is safe
// to inject into an Orchestrator or expose through the internal AI API.
// KnowledgeBaseAuthorizer checks each KB resource before its content is
// returned to the model. Implementations must fail closed.
type KnowledgeBaseAuthorizer interface {
	AuthorizeKnowledgeRead(context.Context, string, string, string) (bool, error)
}

// DataAccess is the single read-only gateway for source retrieval. It is safe
// to inject into an Orchestrator or expose through the internal AI API.
type DataAccess struct {
	DB                  *sql.DB
	KnowledgeAuthorizer KnowledgeBaseAuthorizer
}

func DataSources() []DataSource {
	return []DataSource{
		{ID: "answers", Title: "Ответы на упражнения", Subsystem: "learning_runtime", Storage: "telemetry_events + sessions", Filters: []string{"session_id", "course_id", "exercise_id", "from", "to"}, DataClass: "user_content", Availability: "available", MaxBatchSize: maxDataAccessLimit, Description: "Отправленные и оценённые ответы; null в событии оценки не трактуется как отсутствие исходного ответа."},
		{ID: "interactions", Title: "Хронология взаимодействий", Subsystem: "learning_runtime", Storage: "telemetry_events + sessions", Filters: []string{"session_id", "course_id", "exercise_id", "event_type", "from", "to"}, DataClass: "behavioral_activity", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "telemetry", Title: "Телеметрия активности", Subsystem: "telemetry", Storage: "telemetry_events + sessions", Filters: []string{"session_id", "course_id", "exercise_id", "event_type", "from", "to"}, DataClass: "behavioral_activity", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "sessions", Title: "Сессии обучения", Subsystem: "learning_runtime", Storage: "sessions + telemetry_events", Filters: []string{"session_id", "from", "to"}, DataClass: "activity_history", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "learning_history", Title: "Learning History", Subsystem: "learning_state", Storage: "learning_history_events", Filters: []string{"concept_id", "from", "to"}, DataClass: "learning_evidence", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "concept_states", Title: "Состояния концепций", Subsystem: "learning_state", Storage: "learning_concept_states", Filters: []string{"concept_id"}, DataClass: "learning_state", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "mechanic_states", Title: "Состояния механик", Subsystem: "learning_state", Storage: "learning_concept_mechanic_states", Filters: []string{"concept_id"}, DataClass: "learning_state", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "review_states", Title: "Состояния повторения evidence", Subsystem: "learning_state", Storage: "learning_evidence_review_states", Filters: []string{"concept_id"}, DataClass: "learning_state", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "knowledge_base", Title: "База знаний SisFlow", Subsystem: "knowledge_base", Storage: "Knowledge Access (kb_notes + kb_documents + immutable document versions)", Filters: []string{"query"}, DataClass: "knowledge", Availability: "available", MaxBatchSize: 100, Description: "Единый Knowledge Access ищет кандидатов по KB; каждый материал проверяется универсальным Policy Engine до загрузки содержимого и передачи модели."},
		{ID: "conversation_history", Title: "История диалогов с ИИ", Subsystem: "ai_conversations", Storage: "ai_conversations + ai_conversation_messages + ai_conversation_message_embeddings", Filters: []string{"query", "from", "to"}, DataClass: "conversation_content", Availability: "available", MaxBatchSize: maxDataAccessLimit, Description: "Общий поиск по беседам всех ролей: pgvector и русский полнотекстовый поиск объединяются; к найденной реплике добавляются соседние реплики для восстановления контекста. Без embeddings работает полнотекстовый поиск."},
		{ID: "ai_memory", Title: "Долговременная AI Memory", Subsystem: "ai_memory", Storage: "ai_memories + ai_memory_embeddings", Filters: []string{"query"}, DataClass: "personal_context", Availability: "available", MaxBatchSize: 20, Description: "Читается общим search_user_context через MemoryStore с pgvector и полнотекстовым fallback."},
		{ID: "skill_profiles", Title: "Профили навыков пользователя", Subsystem: "learning_progress", Storage: "user_skill_profiles + skills", Filters: []string{"query"}, DataClass: "learning_state", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "canonical_curriculum", Title: "Каноническая структура тем и навыков", Subsystem: "learning_curriculum", Storage: "modules + module_topics + module_skill_operations + skills + operations", Filters: []string{"query"}, DataClass: "learning_reference", Availability: "available", MaxBatchSize: maxDataAccessLimit},
		{ID: "notifications", Title: "История уведомлений", Subsystem: "notifications", Storage: "notifications", Filters: []string{"from", "to"}, DataClass: "personal_activity", Availability: "available", MaxBatchSize: maxDataAccessLimit, Description: "Читает уведомления local-user через recipient_key или legacy user_id."},
		{ID: "journal", Title: "Дневник и рефлексивные записи", Subsystem: "journal", Storage: "browser localStorage", Filters: []string{}, DataClass: "personal_content", Availability: "todo", MaxBatchSize: 0, Description: "Серверного хранилища полного текста пока нет; см. TODO."},
	}
}

func (d *DataAccess) Read(ctx context.Context, userID string, req DataReadRequest) (DataReadResult, error) {
	if d == nil || d.DB == nil {
		return DataReadResult{}, errors.New("AI data access database is not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		userID = legacySingleUserStorageKey
	}
	if userID != legacySingleUserStorageKey {
		return DataReadResult{}, errors.New("unsupported user scope")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > maxDataAccessLimit {
		return DataReadResult{}, fmt.Errorf("limit must not exceed %d", maxDataAccessLimit)
	}
	if req.Offset < 0 || req.Offset > 1000000 {
		return DataReadResult{}, errors.New("offset is out of range")
	}
	req.Query = strings.TrimSpace(req.Query)
	result := DataReadResult{SourceID: req.SourceID, Records: []ContextEvidence{}, Limit: limit, Offset: req.Offset, RetrievedAt: time.Now().UTC()}
	if req.SourceID == "knowledge_base" {
		if req.Query == "" {
			return result, errors.New("query is required for knowledge_base reads")
		}
		if d.KnowledgeAuthorizer == nil {
			return result, errors.New("knowledge_base authorization is not configured; access denied")
		}
		if strings.TrimSpace(req.RoleID) == "" {
			return result, errors.New("knowledge_base read requires a server-resolved AI role; access denied")
		}
		knowledgeLimit := minInt(limit, 100)
		store := &knowledge.Store{DB: d.DB}
		candidates, err := store.SearchCandidates(ctx, req.Query, knowledgeLimit, req.Offset)
		if err != nil {
			return result, fmt.Errorf("read AI source knowledge_base candidates: %w", err)
		}
		result.Limit = knowledgeLimit
		for _, candidate := range candidates {
			resourceType := ""
			switch candidate.Kind {
			case "note":
				resourceType = "kb_note"
			case "document":
				resourceType = "kb_document"
			default:
				return DataReadResult{SourceID: req.SourceID, Records: []ContextEvidence{}, Limit: knowledgeLimit, Offset: req.Offset, RetrievedAt: time.Now().UTC()}, fmt.Errorf("knowledge_base returned unsupported resource kind %q", candidate.Kind)
			}
			allowed, authErr := d.KnowledgeAuthorizer.AuthorizeKnowledgeRead(ctx, req.RoleID, resourceType, candidate.Code)
			if authErr != nil {
				// An authorization infrastructure failure invalidates the entire
				// retrieval; do not return a partially authorized result set.
				return DataReadResult{SourceID: req.SourceID, Records: []ContextEvidence{}, Limit: knowledgeLimit, Offset: req.Offset, RetrievedAt: time.Now().UTC()}, fmt.Errorf("authorize KB resource %s:%s: %w", resourceType, candidate.Code, authErr)
			}
			if !allowed {
				continue
			}
			// Content is fetched only after an allow decision. The store also
			// verifies that the resource version and policy-relevant attributes
			// have not changed since candidate discovery.
			hit, loadErr := store.LoadCandidateContent(ctx, candidate)
			if loadErr != nil {
				return DataReadResult{SourceID: req.SourceID, Records: []ContextEvidence{}, Limit: knowledgeLimit, Offset: req.Offset, RetrievedAt: time.Now().UTC()}, fmt.Errorf("load authorized KB resource %s:%s: %w", resourceType, candidate.Code, loadErr)
			}
			value, err := json.Marshal(hit)
			if err != nil {
				return DataReadResult{SourceID: req.SourceID, Records: []ContextEvidence{}, Limit: knowledgeLimit, Offset: req.Offset, RetrievedAt: time.Now().UTC()}, err
			}
			result.Records = append(result.Records, ContextEvidence{SourceID: req.SourceID, RecordID: hit.Kind + ":" + hit.Code, ObservedAt: &hit.UpdatedAt, Value: value, ConfidenceKind: DataConfidenceRecorded})
		}
		result.Partial = len(candidates) == knowledgeLimit || len(result.Records) == result.Limit
		if result.Partial {
			result.Warnings = append(result.Warnings, "Результат ограничен страницей поиска или фильтрацией Policy Engine; для продолжения используйте offset.")
		}
		return result, nil
	}
	var query string
	var args []any
	switch req.SourceID {
	case "answers":
		query = `SELECT jsonb_build_object('record_id',te.id::text,'session_id',te.session_id::text,'event_type',te.event_type,'observed_at',te.created_at,'value',te.payload) FROM public.telemetry_events te JOIN public.sessions s ON s.id=te.session_id WHERE s.session_type='activity' AND s.user_id=$1 AND te.event_type IN ('learning_answer_submitted','learning_answer_evaluated') AND ($2='' OR te.session_id::text=$2) AND ($3='' OR COALESCE(te.payload->>'course_id',te.payload->>'courseId','')=$3) AND ($4='' OR COALESCE(te.payload->>'exercise_id',te.payload->>'exerciseId','')=$4) AND ($5::timestamptz IS NULL OR te.created_at >= $5) AND ($6::timestamptz IS NULL OR te.created_at <= $6) ORDER BY te.created_at DESC,te.id DESC LIMIT $7 OFFSET $8`
		args = []any{userID, req.SessionID, req.CourseID, req.ExerciseID, req.From, req.To, limit, req.Offset}
	case "interactions":
		query = `SELECT jsonb_build_object('record_id',te.id::text,'session_id',te.session_id::text,'event_type',te.event_type,'observed_at',te.created_at,'value',te.payload) FROM public.telemetry_events te JOIN public.sessions s ON s.id=te.session_id WHERE s.session_type='activity' AND s.user_id=$1 AND te.event_type IN ('exercise_interaction','exercise_answer_changed','exercise_response_submitted','photo_choice_response_submitted') AND ($2='' OR te.session_id::text=$2) AND ($3='' OR COALESCE(te.payload->>'course_id',te.payload->>'courseId','')=$3) AND ($4='' OR COALESCE(te.payload->>'exercise_id',te.payload->>'exerciseId','')= $4) AND ($5='' OR te.event_type=$5) AND ($6::timestamptz IS NULL OR te.created_at >= $6) AND ($7::timestamptz IS NULL OR te.created_at <= $7) ORDER BY te.created_at DESC,te.id DESC LIMIT $8 OFFSET $9`
		args = []any{userID, req.SessionID, req.CourseID, req.ExerciseID, req.EventType, req.From, req.To, limit, req.Offset}
	case "telemetry":
		query = `SELECT jsonb_build_object('record_id',te.id::text,'session_id',te.session_id::text,'event_type',te.event_type,'observed_at',te.created_at,'value',te.payload) FROM public.telemetry_events te JOIN public.sessions s ON s.id=te.session_id WHERE s.session_type='activity' AND s.user_id=$1 AND ($2='' OR te.session_id::text=$2) AND ($3='' OR COALESCE(te.payload->>'course_id',te.payload->>'courseId','')=$3) AND ($4='' OR COALESCE(te.payload->>'exercise_id',te.payload->>'exerciseId','')=$4) AND ($5='' OR te.event_type=$5) AND ($6::timestamptz IS NULL OR te.created_at >= $6) AND ($7::timestamptz IS NULL OR te.created_at <= $7) ORDER BY te.created_at DESC,te.id DESC LIMIT $8 OFFSET $9`
		args = []any{userID, req.SessionID, req.CourseID, req.ExerciseID, req.EventType, req.From, req.To, limit, req.Offset}
	case "sessions":
		query = `SELECT jsonb_build_object('record_id',s.id::text,'session_id',s.id::text,'observed_at',COALESCE(MAX(te.created_at),s.started_at),'value',jsonb_build_object('status',s.status,'metadata',COALESCE(s.metadata,'{}'::jsonb),'event_count',COUNT(te.id),'first_event_at',MIN(te.created_at),'last_event_at',MAX(te.created_at))) FROM public.sessions s LEFT JOIN public.telemetry_events te ON te.session_id=s.id WHERE s.session_type='activity' AND s.user_id=$1 AND ($2='' OR s.id::text=$2) GROUP BY s.id,s.status,s.metadata,s.started_at HAVING ($3::timestamptz IS NULL OR COALESCE(MAX(te.created_at),s.started_at) >= $3) AND ($4::timestamptz IS NULL OR COALESCE(MAX(te.created_at),s.started_at) <= $4) ORDER BY MAX(te.created_at) DESC NULLS LAST,s.id DESC LIMIT $5 OFFSET $6`
		args = []any{userID, req.SessionID, req.From, req.To, limit, req.Offset}
	case "learning_history":
		query = `SELECT jsonb_build_object('record_id',event_id,'event_type',event_type,'session_id',COALESCE(payload->>'session_id',payload->>'sessionId',''),'observed_at',occurred_at,'value',jsonb_build_object('sequence',sequence,'session_id',COALESCE(payload->>'session_id',payload->>'sessionId',''),'concept_id',concept_id,'evidence_id',evidence_id,'payload',payload)) FROM public.learning_history_events WHERE user_id=$1 AND ($2='' OR COALESCE(concept_id::text,'')=$2) AND ($3::timestamptz IS NULL OR occurred_at >= $3) AND ($4::timestamptz IS NULL OR occurred_at <= $4) ORDER BY sequence DESC LIMIT $5 OFFSET $6`
		args = []any{userID, req.ConceptID, req.From, req.To, limit, req.Offset}
	case "concept_states":
		query = `SELECT jsonb_build_object('record_id',concept_id,'observed_at',updated_at,'value',jsonb_build_object('concept_id',concept_id,'state',state)) FROM public.learning_concept_states WHERE user_id=$1 AND ($2='' OR COALESCE(concept_id::text,'')=$2) ORDER BY updated_at DESC NULLS LAST LIMIT $3 OFFSET $4`
		args = []any{userID, req.ConceptID, limit, req.Offset}
	case "mechanic_states":
		query = `SELECT jsonb_build_object('record_id',concept_id::text||':'||mechanic_id::text,'observed_at',updated_at,'value',jsonb_build_object('concept_id',concept_id,'mechanic_id',mechanic_id,'state',state)) FROM public.learning_concept_mechanic_states WHERE user_id=$1 AND ($2='' OR COALESCE(concept_id::text,'')=$2) ORDER BY updated_at DESC NULLS LAST LIMIT $3 OFFSET $4`
		args = []any{userID, req.ConceptID, limit, req.Offset}
	case "review_states":
		query = `SELECT jsonb_build_object('record_id',concept_id::text||':'||evidence_id::text,'observed_at',updated_at,'value',jsonb_build_object('concept_id',concept_id,'evidence_id',evidence_id,'state',state)) FROM public.learning_evidence_review_states WHERE user_id=$1 AND ($2='' OR COALESCE(concept_id::text,'')=$2) ORDER BY updated_at DESC NULLS LAST LIMIT $3 OFFSET $4`
		args = []any{userID, req.ConceptID, limit, req.Offset}
	case "conversation_history":
		// Each result includes nearby dialogue turns. Keep the match count small
		// so the combined evidence remains within the Orchestrator context budget.
		result.Limit = minInt(limit, 3)
		// Merge vector and Russian full-text candidates using reciprocal-rank
		// fusion. Full-text retrieval remains available when embeddings are not
		// configured or older messages have not yet been vector-indexed.
		vector := ""
		if len(req.QueryEmbedding) == 1536 && strings.TrimSpace(req.EmbeddingModel) != "" {
			vector = vectorLiteral(req.QueryEmbedding)
		}
		query = `WITH q AS (
			SELECT CASE
				WHEN $2='' OR cardinality(tsvector_to_array(to_tsvector('russian',$2)))=0 THEN NULL
				ELSE to_tsquery('russian', array_to_string(tsvector_to_array(to_tsvector('russian',$2)), ' | '))
			END AS tsq
		), vector_matches AS (
			SELECT c.id AS conversation_id,c.active_role,m.id,m.role,m.content,m.metadata,m.created_at,
				ROW_NUMBER() OVER (ORDER BY e.embedding <=> NULLIF($3,'')::vector) AS match_position,
				'pgvector'::text AS retrieval_mode
			FROM public.ai_conversation_message_embeddings e
			JOIN public.ai_conversation_messages m ON m.id=e.message_id
			JOIN public.ai_conversations c ON c.id=m.conversation_id
			WHERE c.user_id=$1 AND m.role IN ('user','assistant')
			  AND NULLIF($3,'') IS NOT NULL AND e.embedding_model=$4
			  AND (1-(e.embedding <=> NULLIF($3,'')::vector)) >= 0.65
			  AND ($5::timestamptz IS NULL OR m.created_at >= $5)
			  AND ($6::timestamptz IS NULL OR m.created_at <= $6)
			  AND (NULLIF($9,'') IS NULL OR c.id<>NULLIF($9,'')::uuid OR m.id<$10)
			ORDER BY e.embedding <=> NULLIF($3,'')::vector LIMIT $7
		), text_matches AS (
			SELECT c.id AS conversation_id,c.active_role,m.id,m.role,m.content,m.metadata,m.created_at,
				ROW_NUMBER() OVER (ORDER BY ts_rank_cd(to_tsvector('russian',m.content),q.tsq) DESC,m.created_at DESC) AS match_position,
				'full_text_russian'::text AS retrieval_mode
			FROM public.ai_conversation_messages m
			JOIN public.ai_conversations c ON c.id=m.conversation_id
			CROSS JOIN q
			WHERE c.user_id=$1 AND m.role IN ('user','assistant')
			  AND q.tsq IS NOT NULL AND to_tsvector('russian',m.content) @@ q.tsq
			  AND ($5::timestamptz IS NULL OR m.created_at >= $5)
			  AND ($6::timestamptz IS NULL OR m.created_at <= $6)
			  AND (NULLIF($9,'') IS NULL OR c.id<>NULLIF($9,'')::uuid OR m.id<$10)
			ORDER BY ts_rank_cd(to_tsvector('russian',m.content),q.tsq) DESC,m.created_at DESC LIMIT $7
		), combined AS (
			SELECT * FROM vector_matches
			UNION ALL
			SELECT * FROM text_matches
		), matches AS (
			SELECT conversation_id,active_role,id,role,content,metadata,created_at,
				SUM(1.0/(60.0+match_position))::double precision AS score,
				string_agg(DISTINCT retrieval_mode,'+') AS retrieval_mode
			FROM combined
			GROUP BY conversation_id,active_role,id,role,content,metadata,created_at
		), top_matches AS (
			SELECT * FROM matches ORDER BY score DESC,created_at DESC,id DESC LIMIT $7 OFFSET $8
		)
		SELECT jsonb_build_object('record_id',m.id::text,'observed_at',m.created_at,
			'value',jsonb_build_object('conversation_id',m.conversation_id,'active_role',m.active_role,
			'message_role',m.role,'content',left(m.content,1500),'metadata',m.metadata,
			'retrieval_mode',m.retrieval_mode,'score',m.score,
			'context_messages',COALESCE(ctx.context_messages,'[]'::jsonb)))
		FROM top_matches m
		LEFT JOIN LATERAL (
			SELECT jsonb_agg(jsonb_build_object('message_role',nearby.role,'content',nearby.content,'created_at',nearby.created_at)
				ORDER BY nearby.created_at,nearby.id) AS context_messages
			FROM (
				(SELECT m2.id,m2.role,left(m2.content,500) AS content,m2.created_at
				 FROM public.ai_conversation_messages m2
				 WHERE m2.conversation_id=m.conversation_id AND m2.role IN ('user','assistant')
				   AND (m2.created_at,m2.id) < (m.created_at,m.id)
				 ORDER BY m2.created_at DESC,m2.id DESC LIMIT 2)
				UNION ALL
				(SELECT m2.id,m2.role,left(m2.content,500) AS content,m2.created_at
				 FROM public.ai_conversation_messages m2
				 WHERE m2.conversation_id=m.conversation_id AND m2.role IN ('user','assistant')
				   AND (m2.created_at,m2.id) > (m.created_at,m.id)
				 ORDER BY m2.created_at,m2.id LIMIT 2)
			) nearby
		) ctx ON true
		ORDER BY m.score DESC,m.created_at DESC,m.id DESC`
		args = []any{userID, req.Query, vector, req.EmbeddingModel, req.From, req.To, result.Limit, req.Offset, req.CurrentConversationID, req.CurrentHistoryFloorID}
	case "skill_profiles":
		query = `SELECT jsonb_build_object('record_id',usp.skill_id::text,
			'observed_at',COALESCE(usp.last_assessed_at,usp.updated_at),
			'value',jsonb_build_object('skill_id',usp.skill_id::text,'skill_code',COALESCE(sk.code,''),
			'skill_name',COALESCE(sk.name,''),'level',usp.level,'total_attempts',usp.total_attempts,
			'total_correct',usp.total_correct,'last_assessed_at',usp.last_assessed_at,'updated_at',usp.updated_at))
		FROM public.user_skill_profiles usp
		LEFT JOIN public.skills sk ON sk.id=usp.skill_id
		WHERE usp.user_id=$1 AND ($2='' OR COALESCE(sk.code,'') ILIKE '%'||$2||'%' OR COALESCE(sk.name,'') ILIKE '%'||$2||'%')
		ORDER BY usp.updated_at DESC NULLS LAST,sk.code LIMIT $3 OFFSET $4`
		args = []any{userID, req.Query, limit, req.Offset}
	case "canonical_curriculum":
		query = `WITH skill_ops AS (
			SELECT mt.id AS topic_id,mt.module_id,mt.code AS topic_code,mt.title AS topic_title,
				COALESCE(to_jsonb(m)->>'title',to_jsonb(m)->>'name',to_jsonb(m)->>'code','') AS module_title,
				sk.id AS skill_id,sk.code AS skill_code,sk.name AS skill_name,COALESCE(sk.description,'') AS description,
				jsonb_agg(jsonb_build_object('operation_code',op.code,'operation_name',op.name) ORDER BY op.code) AS operations
			FROM public.module_skill_operations mso
			JOIN public.module_topics mt ON mt.id=mso.topic_id
			JOIN public.modules m ON m.id=mt.module_id
			JOIN public.skills sk ON sk.id=mso.skill_id
			JOIN public.operations op ON op.id=mso.operation_id
			WHERE ($1='' OR mt.code ILIKE '%'||$1||'%' OR mt.title ILIKE '%'||$1||'%'
				OR sk.code ILIKE '%'||$1||'%' OR sk.name ILIKE '%'||$1||'%'
				OR op.code ILIKE '%'||$1||'%' OR op.name ILIKE '%'||$1||'%'
				OR COALESCE(to_jsonb(m)->>'title',to_jsonb(m)->>'name',to_jsonb(m)->>'code','') ILIKE '%'||$1||'%')
			GROUP BY mt.id,mt.module_id,mt.code,mt.title,
				COALESCE(to_jsonb(m)->>'title',to_jsonb(m)->>'name',to_jsonb(m)->>'code',''),
				sk.id,sk.code,sk.name,sk.description
		), topics AS (
			SELECT module_id,module_title,topic_id,topic_code,topic_title,
				jsonb_agg(jsonb_build_object('skill_id',skill_id::text,'skill_code',skill_code,
				'skill_name',skill_name,'description',description,'operations',operations) ORDER BY skill_code) AS skills
			FROM skill_ops GROUP BY module_id,module_title,topic_id,topic_code,topic_title
		)
		SELECT jsonb_build_object('record_id',topic_id::text,'value',jsonb_build_object(
			'module_id',module_id::text,'module_title',module_title,'topic_id',topic_id::text,
			'topic_code',topic_code,'topic_title',topic_title,'skills',skills))
		FROM topics ORDER BY module_id,topic_code,topic_id LIMIT $2 OFFSET $3`
		args = []any{req.Query, limit, req.Offset}
	case "notifications":
		query = `SELECT jsonb_build_object('record_id',n.id::text,'observed_at',n.created_at,
			'value',jsonb_build_object('notification_type',n.notification_type,'title',n.title,'body',n.body,
			'source_event_id',n.source_event_id,'created_at',n.created_at,'read_at',n.read_at,
			'delivery_metadata',n.delivery_metadata))
		FROM public.notifications n
		WHERE (n.recipient_key=$1 OR (n.recipient_key IS NULL AND n.user_id::text=$1))
		  AND ($2::timestamptz IS NULL OR n.created_at >= $2)
		  AND ($3::timestamptz IS NULL OR n.created_at <= $3)
		ORDER BY n.created_at DESC,n.id DESC LIMIT $4 OFFSET $5`
		args = []any{userID, req.From, req.To, limit, req.Offset}
	default:
		for _, source := range DataSources() {
			if source.ID == req.SourceID {
				return result, fmt.Errorf("%w: %s (%s)", ErrDataSourceUnavailable, req.SourceID, source.Availability)
			}
		}
		return result, fmt.Errorf("%w: %s", ErrUnknownDataSource, req.SourceID)
	}
	rows, err := d.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return result, fmt.Errorf("read AI source %s: %w", req.SourceID, err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return result, err
		}
		var envelope struct {
			RecordID   string          `json:"record_id"`
			SessionID  string          `json:"session_id"`
			EventType  string          `json:"event_type"`
			ObservedAt *time.Time      `json:"observed_at"`
			Value      json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return result, fmt.Errorf("decode AI source %s record: %w", req.SourceID, err)
		}
		if len(envelope.Value) == 0 {
			envelope.Value = json.RawMessage(`null`)
		}
		result.Records = append(result.Records, ContextEvidence{SourceID: req.SourceID, RecordID: envelope.RecordID, SessionID: envelope.SessionID, EventType: envelope.EventType, ObservedAt: envelope.ObservedAt, Value: envelope.Value, ConfidenceKind: DataConfidenceRecorded})
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	result.Partial = len(result.Records) == result.Limit
	if result.Partial {
		result.Warnings = append(result.Warnings, "Результат ограничен limit; для продолжения используйте offset.")
	}
	return result, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// DataReader is the interface consumed by the AI Orchestrator. Implementations
// must be read-only and enforce the server-resolved user scope.
type DataReader interface {
	Read(context.Context, string, DataReadRequest) (DataReadResult, error)
}
