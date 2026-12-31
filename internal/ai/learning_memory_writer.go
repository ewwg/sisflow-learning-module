package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
)

// LearningMemoryWriter consolidates canonical learning evidence into one durable
// experience memory per topic/skill pair. Raw attempts remain in telemetry;
// this writer stores an aggregate interpretation and traceable evidence.
type LearningMemoryWriter struct {
	DB    *sql.DB
	Embed func(context.Context, string) ([]float64, string, error)
}

type learningMemoryAggregate struct {
	TopicID                      string          `json:"topic_id"`
	TopicCode                    string          `json:"topic_code"`
	TopicTitle                   string          `json:"topic_title"`
	SkillID                      string          `json:"skill_id"`
	SkillCode                    string          `json:"skill_code"`
	SkillName                    string          `json:"skill_name"`
	Attempts                     int             `json:"attempts"`
	Correct                      int             `json:"correct"`
	ExerciseCount                int             `json:"exercise_count"`
	ActiveDays                   int             `json:"active_days"`
	ActiveSessions               int             `json:"active_sessions"`
	PostSuccessErrorCount        int             `json:"post_success_error_count"`
	PostSuccessErrorDays         int             `json:"post_success_error_days"`
	AfterLastRecurrenceAttempts  int             `json:"after_last_recurrence_attempts"`
	AfterLastRecurrenceCorrect   int             `json:"after_last_recurrence_correct"`
	AfterLastRecurrenceExercises int             `json:"after_last_recurrence_exercise_count"`
	AfterLastRecurrenceDays      int             `json:"after_last_recurrence_active_days"`
	FirstSeen                    string          `json:"first_seen"`
	LastSeen                     string          `json:"last_seen"`
	FirstSuccessAt               string          `json:"first_success_at,omitempty"`
	LastSuccessAt                string          `json:"last_success_at,omitempty"`
	FirstPostSuccessErrorAt      string          `json:"first_post_success_error_at,omitempty"`
	LastPostSuccessErrorAt       string          `json:"last_post_success_error_at,omitempty"`
	Evidence                     json.RawMessage `json:"evidence"`
}

// UpdateFromCompletedAttempt refreshes memories for canonical skills evidenced
// by the just-completed exercise. It deliberately follows the same canonical
// topic -> skill -> operation joins as rebuildSessionSkillResultsTx; it never
// guesses a skill from a display name or a course-local unit identifier.
func (w *LearningMemoryWriter) UpdateFromCompletedAttempt(ctx context.Context, sessionID, exerciseID string) (int, error) {
	if w == nil || w.DB == nil {
		return 0, fmt.Errorf("learning memory writer database is unavailable")
	}
	if sessionID == "" || exerciseID == "" {
		return 0, nil
	}

	rows, err := w.DB.QueryContext(ctx, `
WITH valid AS (
    SELECT mt.id::text AS topic_id, mt.code AS topic_code, mt.title AS topic_title,
           sk.id::text AS skill_id, sk.code AS skill_code, sk.name AS skill_name,
           te.session_id, te.id AS event_id, te.created_at,
           CASE WHEN jsonb_typeof(te.payload->'correct')='boolean'
                THEN (te.payload->>'correct')::boolean END AS correct,
           COALESCE(NULLIF(te.payload->>'course_id',''), NULLIF(te.payload->>'courseId',''), '') AS course_id,
           COALESCE(NULLIF(te.payload->>'exercise_id',''), NULLIF(te.payload->>'exerciseId',''),
                    NULLIF(te.payload->>'unit_id',''), NULLIF(te.payload->>'unitId',''), te.task_id, '') AS exercise_id
    FROM public.telemetry_events te
    JOIN public.sessions s ON s.id=te.session_id AND s.user_id=$1
    JOIN public.module_topics mt
      ON (NULLIF(te.payload->>'topic_id','') IS NOT NULL AND mt.id::text=te.payload->>'topic_id')
      OR (NULLIF(te.payload->>'module_code','') IS NOT NULL
          AND NULLIF(te.payload->>'topic_code','') IS NOT NULL
          AND mt.code=te.payload->>'topic_code')
    JOIN public.modules m ON m.id=mt.module_id
      AND (COALESCE(te.payload->>'module_code','')='' OR m.code=te.payload->>'module_code')
    JOIN public.module_skill_operations mso ON mso.topic_id=mt.id
    JOIN public.skills sk ON sk.id=mso.skill_id
      AND (COALESCE(te.payload->>'skill_code','')='' OR sk.code=te.payload->>'skill_code')
    JOIN public.operations op ON op.id=mso.operation_id AND op.code=te.payload->>'operation'
    WHERE te.event_type='learning_answer_evaluated'
      AND jsonb_typeof(te.payload->'correct')='boolean'
      AND COALESCE(te.payload->>'operation','')<>''
      AND (COALESCE(te.payload->>'topic_id','')<>'' OR
           (COALESCE(te.payload->>'module_code','')<>'' AND
            COALESCE(te.payload->>'topic_code','')<>'' AND
            COALESCE(te.payload->>'skill_code','')<>''))
), target AS (
    SELECT DISTINCT topic_id, skill_id
    FROM valid
    WHERE session_id=$2 AND exercise_id=$3
), sequenced AS (
    SELECT v.*,
           MAX(v.created_at) FILTER (WHERE v.correct) OVER prior_events AS prior_success_at,
           MIN(v.created_at) FILTER (WHERE NOT v.correct) OVER prior_events AS first_prior_error_at
    FROM valid v
    JOIN target t USING(topic_id,skill_id)
    WINDOW prior_events AS (
        PARTITION BY v.topic_id, v.skill_id
        ORDER BY v.created_at, v.event_id
        ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING
    )
), sequenced_order AS (
    SELECT s.*,
           MAX(s.event_id) FILTER (WHERE s.correct AND s.created_at=s.prior_success_at) OVER prior_events AS prior_success_event_id,
           MIN(s.event_id) FILTER (WHERE NOT s.correct AND s.created_at=s.first_prior_error_at) OVER prior_events AS first_prior_error_event_id
    FROM sequenced s
    WINDOW prior_events AS (
        PARTITION BY s.topic_id, s.skill_id
        ORDER BY s.created_at, s.event_id
        ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING
    )
), marked AS (
    SELECT s.*,
           (NOT s.correct
            AND s.prior_success_at IS NOT NULL
            AND s.first_prior_error_at IS NOT NULL
            AND (
                s.first_prior_error_at < s.prior_success_at
                OR (s.first_prior_error_at = s.prior_success_at
                    AND s.first_prior_error_event_id < s.prior_success_event_id)
            )
            AND (s.created_at AT TIME ZONE 'UTC')::date > (s.prior_success_at AT TIME ZONE 'UTC')::date
           ) AS recurrence_error
    FROM sequenced_order s
), tracked AS (
    SELECT m.*,
           MAX(m.created_at) FILTER (WHERE m.recurrence_error) OVER (
               PARTITION BY m.topic_id, m.skill_id
               ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING
           ) AS last_recurrence_at
    FROM marked m
), tracked_order AS (
    SELECT t.*,
           MAX(t.event_id) FILTER (WHERE t.recurrence_error AND t.created_at=t.last_recurrence_at) OVER (
               PARTITION BY t.topic_id, t.skill_id
               ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING
           ) AS last_recurrence_event_id
    FROM tracked t
), rollup AS (
    SELECT v.topic_id, v.topic_code, v.topic_title,
           v.skill_id, v.skill_code, v.skill_name,
           COUNT(*)::integer AS attempts,
           COUNT(*) FILTER (WHERE v.correct)::integer AS correct,
           COUNT(DISTINCT NULLIF(COALESCE(v.course_id,'') || ':' || v.exercise_id, ':'))::integer AS exercise_count,
           COUNT(DISTINCT (v.created_at AT TIME ZONE 'UTC')::date)::integer AS active_days,
           COUNT(DISTINCT v.session_id)::integer AS active_sessions,
           COUNT(*) FILTER (WHERE v.recurrence_error)::integer AS post_success_error_count,
           COUNT(DISTINCT (v.created_at AT TIME ZONE 'UTC')::date)
               FILTER (WHERE v.recurrence_error)::integer AS post_success_error_days,
           COUNT(*) FILTER (WHERE v.last_recurrence_at IS NOT NULL AND (v.created_at > v.last_recurrence_at OR (v.created_at=v.last_recurrence_at AND v.event_id > v.last_recurrence_event_id)))::integer AS after_last_recurrence_attempts,
           COUNT(*) FILTER (WHERE v.last_recurrence_at IS NOT NULL AND (v.created_at > v.last_recurrence_at OR (v.created_at=v.last_recurrence_at AND v.event_id > v.last_recurrence_event_id)) AND v.correct)::integer AS after_last_recurrence_correct,
           COUNT(DISTINCT NULLIF(COALESCE(v.course_id,'') || ':' || v.exercise_id, ':')) FILTER (WHERE v.last_recurrence_at IS NOT NULL AND (v.created_at > v.last_recurrence_at OR (v.created_at=v.last_recurrence_at AND v.event_id > v.last_recurrence_event_id)))::integer AS after_last_recurrence_exercise_count,
           COUNT(DISTINCT (v.created_at AT TIME ZONE 'UTC')::date) FILTER (WHERE v.last_recurrence_at IS NOT NULL AND (v.created_at > v.last_recurrence_at OR (v.created_at=v.last_recurrence_at AND v.event_id > v.last_recurrence_event_id)))::integer AS after_last_recurrence_active_days,
           MIN(v.created_at)::text AS first_seen,
           MAX(v.created_at)::text AS last_seen,
           COALESCE((MIN(v.created_at) FILTER (WHERE v.correct))::text,'') AS first_success_at,
           COALESCE((MAX(v.created_at) FILTER (WHERE v.correct))::text,'') AS last_success_at,
           COALESCE((MIN(v.created_at) FILTER (WHERE v.recurrence_error))::text,'') AS first_post_success_error_at,
           COALESCE((MAX(v.created_at) FILTER (WHERE v.recurrence_error))::text,'') AS last_post_success_error_at,
           COALESCE((
               SELECT jsonb_agg(x.item ORDER BY x.created_at DESC, x.event_id DESC)
               FROM (
                   SELECT jsonb_build_object(
                       'session_id',v2.session_id::text,
                       'event_id',v2.event_id::text,
                       'exercise_id',v2.exercise_id,
                       'course_id',v2.course_id,
                       'correct',v2.correct,
                       'created_at',v2.created_at,
                       'recurrence_error',v2.recurrence_error,
                       'prior_success_at',v2.prior_success_at,
                       'prior_success_event_id',v2.prior_success_event_id,
                       'first_prior_error_at',v2.first_prior_error_at,
                       'first_prior_error_event_id',v2.first_prior_error_event_id,
                       'last_recurrence_at',v2.last_recurrence_at,
                       'last_recurrence_event_id',v2.last_recurrence_event_id
                   ) AS item, v2.created_at, v2.event_id
                   FROM tracked_order v2
                   WHERE v2.topic_id=v.topic_id AND v2.skill_id=v.skill_id
                   ORDER BY v2.created_at DESC, v2.event_id DESC
                   LIMIT 20
               ) x
           ), '[]'::jsonb)::text AS evidence
    FROM tracked_order v
    GROUP BY v.topic_id,v.topic_code,v.topic_title,v.skill_id,v.skill_code,v.skill_name
)
SELECT topic_id,topic_code,topic_title,skill_id,skill_code,skill_name,
       attempts,correct,exercise_count,active_days,active_sessions,
       post_success_error_count,post_success_error_days,
       after_last_recurrence_attempts,after_last_recurrence_correct,
       after_last_recurrence_exercise_count,after_last_recurrence_active_days,
       first_seen,last_seen,first_success_at,last_success_at,
       first_post_success_error_at,last_post_success_error_at,evidence
FROM rollup`, legacySingleUserStorageKey, sessionID, exerciseID)
	if err != nil {
		return 0, fmt.Errorf("query canonical learning evidence: %w", err)
	}
	aggregates := make([]learningMemoryAggregate, 0)
	for rows.Next() {
		var a learningMemoryAggregate
		if err := rows.Scan(
			&a.TopicID, &a.TopicCode, &a.TopicTitle, &a.SkillID, &a.SkillCode, &a.SkillName,
			&a.Attempts, &a.Correct, &a.ExerciseCount, &a.ActiveDays, &a.ActiveSessions,
			&a.PostSuccessErrorCount, &a.PostSuccessErrorDays,
			&a.AfterLastRecurrenceAttempts, &a.AfterLastRecurrenceCorrect,
			&a.AfterLastRecurrenceExercises, &a.AfterLastRecurrenceDays,
			&a.FirstSeen, &a.LastSeen,
			&a.FirstSuccessAt, &a.LastSuccessAt, &a.FirstPostSuccessErrorAt, &a.LastPostSuccessErrorAt, &a.Evidence,
		); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("scan learning memory aggregate: %w", err)
		}
		aggregates = append(aggregates, a)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate canonical learning evidence: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("close canonical learning evidence rows: %w", err)
	}

	type pendingEmbedding struct {
		memoryID string
		topicID  string
		skillID  string
		content  string
	}
	pending := make([]pendingEmbedding, 0, len(aggregates))
	updated := 0
	for _, a := range aggregates {
		content, state := learningExperienceText(a)
		confidence := 0.55
		if a.Attempts >= 3 {
			confidence = 0.70
		}
		if a.Attempts >= 8 || a.PostSuccessErrorDays >= 2 || a.AfterLastRecurrenceAttempts >= 3 {
			confidence = 0.82
		}
		metadata, err := json.Marshal(map[string]any{
			"source":   "learning_telemetry",
			"topic_id": a.TopicID, "topic_code": a.TopicCode, "topic_title": a.TopicTitle,
			"skill_id": a.SkillID, "skill_code": a.SkillCode, "skill_name": a.SkillName,
			"state":    state,
			"attempts": a.Attempts, "correct": a.Correct,
			"exercise_count": a.ExerciseCount, "active_days": a.ActiveDays, "active_sessions": a.ActiveSessions,
			"post_success_error_count":             a.PostSuccessErrorCount,
			"post_success_error_days":              a.PostSuccessErrorDays,
			"after_last_recurrence_attempts":       a.AfterLastRecurrenceAttempts,
			"after_last_recurrence_correct":        a.AfterLastRecurrenceCorrect,
			"after_last_recurrence_exercise_count": a.AfterLastRecurrenceExercises,
			"after_last_recurrence_active_days":    a.AfterLastRecurrenceDays,
			"first_seen":                           a.FirstSeen, "last_seen": a.LastSeen,
			"first_success_at": a.FirstSuccessAt, "last_success_at": a.LastSuccessAt,
			"first_post_success_error_at": a.FirstPostSuccessErrorAt,
			"last_post_success_error_at":  a.LastPostSuccessErrorAt,
			"evidence":                    json.RawMessage(a.Evidence),
		})
		if err != nil {
			return updated, fmt.Errorf("encode learning memory metadata: %w", err)
		}

		key := "learning:topic:" + a.TopicID + ":skill:" + a.SkillID
		tx, err := w.DB.BeginTx(ctx, nil)
		if err != nil {
			return updated, fmt.Errorf("begin learning memory upsert: %w", err)
		}
		var memoryID string
		err = tx.QueryRowContext(ctx, `
INSERT INTO public.ai_memories(user_id,memory_type,content,normalized_key,importance,confidence,metadata,status)
VALUES($1,'experience',$2,$3,4,$4,$5::jsonb,'active')
ON CONFLICT (user_id,normalized_key) WHERE status='active' AND normalized_key<>''
DO UPDATE SET content=EXCLUDED.content,
              importance=GREATEST(public.ai_memories.importance,EXCLUDED.importance),
              confidence=EXCLUDED.confidence,
              metadata=EXCLUDED.metadata,
              updated_at=now()
RETURNING id::text`, legacySingleUserStorageKey, content, key, confidence, string(metadata)).Scan(&memoryID)
		if err != nil {
			_ = tx.Rollback()
			return updated, fmt.Errorf("upsert learning experience memory %s: %w", key, err)
		}
		// If a new embedding will be attempted, remove a stale vector atomically
		// with the content update. Russian full-text retrieval remains available
		// if the provider is unavailable; an old vector must not represent new text.
		if w.Embed != nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM public.ai_memory_embeddings WHERE memory_id=$1::uuid`, memoryID); err != nil {
				_ = tx.Rollback()
				return updated, fmt.Errorf("remove stale learning memory embedding %s: %w", key, err)
			}
		}
		if err := tx.Commit(); err != nil {
			return updated, fmt.Errorf("commit learning memory %s: %w", key, err)
		}
		updated++
		pending = append(pending, pendingEmbedding{memoryID: memoryID, topicID: a.TopicID, skillID: a.SkillID, content: content})
	}

	// Persist all durable memory rows before making optional provider calls.
	// An embedding timeout must never erase the learning experience itself.
	if w.Embed != nil {
		for _, item := range pending {
			vector, model, embedErr := w.Embed(ctx, item.content)
			if embedErr != nil {
				log.Printf("[AI][warn] event=ai.memory.learning_embedding_failed topic_id=%q skill_id=%q error=%q", item.topicID, item.skillID, embedErr)
				continue
			}
			if len(vector) != 1536 {
				log.Printf("[AI][warn] event=ai.memory.learning_embedding_invalid topic_id=%q skill_id=%q dimensions=%d", item.topicID, item.skillID, len(vector))
				continue
			}
			_, err := w.DB.ExecContext(ctx, `
INSERT INTO public.ai_memory_embeddings(memory_id,embedding,embedding_model)
VALUES($1::uuid,$2::vector,$3)
ON CONFLICT(memory_id) DO UPDATE
SET embedding=EXCLUDED.embedding,embedding_model=EXCLUDED.embedding_model,created_at=now()`,
				item.memoryID, vectorLiteral(vector), model)
			if err != nil {
				log.Printf("[AI][warn] event=ai.memory.learning_embedding_store_failed topic_id=%q skill_id=%q error=%q", item.topicID, item.skillID, err)
			}
		}
	}

	return updated, nil
}

func learningExperienceText(a learningMemoryAggregate) (string, string) {
	state := "developing"
	rate := 0.0
	if a.Attempts > 0 {
		rate = float64(a.Correct) / float64(a.Attempts)
	}
	afterRecurrenceRate := 0.0
	if a.AfterLastRecurrenceAttempts > 0 {
		afterRecurrenceRate = float64(a.AfterLastRecurrenceCorrect) / float64(a.AfterLastRecurrenceAttempts)
	}
	switch {
	case a.PostSuccessErrorDays > 0 && a.AfterLastRecurrenceAttempts >= 5 &&
		a.AfterLastRecurrenceCorrect >= 4 && afterRecurrenceRate >= 0.90 &&
		a.AfterLastRecurrenceExercises >= 3 && a.AfterLastRecurrenceDays >= 2:
		state = "mastered_after_recurrence"
	case a.PostSuccessErrorDays > 0 && a.AfterLastRecurrenceAttempts >= 3 &&
		a.AfterLastRecurrenceCorrect >= 2 && afterRecurrenceRate >= 0.80 &&
		a.AfterLastRecurrenceExercises >= 2:
		state = "proficient_after_recurrence"
	case a.PostSuccessErrorDays > 0 && a.AfterLastRecurrenceAttempts > 0 && a.AfterLastRecurrenceCorrect > 0:
		state = "recovering_after_recurrence"
	case a.PostSuccessErrorDays > 0 && a.AfterLastRecurrenceAttempts > 0:
		state = "unresolved_after_recurrence"
	case a.PostSuccessErrorDays >= 2:
		state = "recurring_difficulty_after_success"
	case a.PostSuccessErrorDays == 1:
		state = "difficulty_reappeared_after_success"
	case a.Attempts >= 5 && a.Correct >= 4 && rate >= 0.90 && a.ExerciseCount >= 3 && a.ActiveDays >= 2:
		state = "mastered"
	case a.Attempts >= 3 && a.Correct >= 2 && rate >= 0.80 && a.ExerciseCount >= 2:
		state = "proficient"
	case a.Correct >= 2 && rate >= 0.50:
		state = "developing"
	case a.Attempts >= 3:
		state = "difficulty"
	default:
		state = "introduced"
	}

	topic := a.TopicTitle
	if topic == "" {
		topic = a.TopicCode
	}
	skill := a.SkillName
	if skill == "" {
		skill = a.SkillCode
	}
	content := fmt.Sprintf(
		"Учебный опыт SisFlow по теме «%s» (topic_id=%s, topic_code=%s), навыку «%s» (skill_id=%s, skill_code=%s): %s (%s). Зафиксировано %d оценённых попыток, правильных ответов %d; упражнений %d; учебных дней %d; сессий %d. Это агрегат наблюдений, а не характеристика способностей пользователя.",
		topic, a.TopicID, a.TopicCode, skill, a.SkillID, a.SkillCode,
		learningExperienceStateLabel(state), state,
		a.Attempts, a.Correct, a.ExerciseCount, a.ActiveDays, a.ActiveSessions,
	)
	if a.FirstSuccessAt != "" {
		content += fmt.Sprintf(" Первое правильное выполнение зафиксировано %s; последнее — %s.", a.FirstSuccessAt, a.LastSuccessAt)
	}
	if a.PostSuccessErrorDays > 0 {
		content += fmt.Sprintf(
			" После ранее зафиксированных ошибок и последующего правильного выполнения ошибки снова возникали в %d более поздних учебных днях (%d ошибочных ответов). Первое повторное затруднение: %s; последнее: %s.",
			a.PostSuccessErrorDays, a.PostSuccessErrorCount,
			a.FirstPostSuccessErrorAt, a.LastPostSuccessErrorAt,
		)
		if a.AfterLastRecurrenceAttempts > 0 {
			content += fmt.Sprintf(
				" После последнего повторного затруднения зафиксировано ещё %d попыток, из них %d правильных, в %d упражнениях и %d учебных днях.",
				a.AfterLastRecurrenceAttempts, a.AfterLastRecurrenceCorrect,
				a.AfterLastRecurrenceExercises, a.AfterLastRecurrenceDays,
			)
		}
		if state == "unresolved_after_recurrence" {
			content += " После последнего повторного затруднения пока не зафиксировано правильного ответа."
		} else if state == "recovering_after_recurrence" {
			content += " После последнего повторного затруднения появились правильные ответы; устойчивость ещё требует подтверждения."
		}
		content += " История прежних ошибок сохранена; текущее состояние учитывает результаты после последнего повторного затруднения."
	}
	return content, state
}

// learningExperienceStateLabel keeps the stored experience useful to the model
// without requiring it to infer the meaning of internal state identifiers.
func learningExperienceStateLabel(state string) string {
	switch state {
	case "introduced":
		return "навык впервые подтверждён в учебной истории"
	case "difficulty":
		return "наблюдаются затруднения при выполнении"
	case "developing":
		return "идёт освоение; есть правильные и ошибочные ответы"
	case "proficient":
		return "результат преимущественно правильный, устойчивость ещё требует подтверждения"
	case "mastered":
		return "устойчивое освоение подтверждено разными упражнениями и учебными днями"
	case "difficulty_reappeared_after_success":
		return "ошибки вернулись после ранее успешного выполнения"
	case "recurring_difficulty_after_success":
		return "ошибки повторно возникали после успеха в разные учебные дни"
	case "unresolved_after_recurrence":
		return "после последнего повторного затруднения пока нет успешной попытки"
	case "recovering_after_recurrence":
		return "после повторного затруднения появились успешные попытки, но устойчивость ещё не подтверждена"
	case "proficient_after_recurrence":
		return "после повторного затруднения результат снова преимущественно правильный; требуется дальнейшее подтверждение"
	case "mastered_after_recurrence":
		return "после повторного затруднения устойчивое освоение снова подтверждено"
	default:
		return "состояние освоения требует дополнительного наблюдения"
	}
}
