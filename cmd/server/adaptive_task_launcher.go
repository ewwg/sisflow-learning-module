package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/sisflow/learning-module/internal/httpapi"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

// LaunchTask enters the exercise referenced by a published Variant through the
// existing course LearningRuntime. The TaskInstance ID is the idempotency key
// in the existing session journal; no second runtime or persistence store is
// introduced.
func (a *learningApp) LaunchTask(ctx context.Context, sessionID, courseID, exerciseID, taskInstanceID string) (json.RawMessage, error) {
	if a == nil {
		return nil, fmt.Errorf("learning application is nil")
	}
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(courseID) == "" || strings.TrimSpace(exerciseID) == "" || strings.TrimSpace(taskInstanceID) == "" {
		return nil, fmt.Errorf("session_id, course_id, exercise_id, and task_instance_id are required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.sessions == nil {
		a.sessions = make(map[string]*learningruntime.Session)
	}
	if a.journals == nil {
		a.journals = make(map[string][]json.RawMessage)
	}
	key := sessionID + "::" + courseID
	session, ok := a.sessions[key]
	if !ok {
		var err error
		session, a.journals[key], err = a.restoreSession(sessionID, courseID)
		if err != nil {
			return nil, fmt.Errorf("restore LearningRuntime session: %w", err)
		}
		a.sessions[key] = session
	}

	unitID, err := exerciseUnitID(session.Runtime, exerciseID)
	if err != nil {
		return nil, err
	}
	if existingUnit, found := journalRequestTarget(a.journals[key], taskInstanceID); found {
		if existingUnit != unitID {
			return nil, fmt.Errorf("task_instance_id %q was already used for another exercise", taskInstanceID)
		}
		return learningRuntimeResponseWithTaskInstance(courseID, session.Runtime, taskInstanceID, exerciseID, existingUnit)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, err = session.Runtime.HandleAction(learningruntime.ActionJump, learningruntime.ActionInput{Answer: unitID})
	if err != nil {
		return nil, fmt.Errorf("jump LearningRuntime to unit %q: %w", unitID, err)
	}

	now := time.Now().UTC()
	raw, err := json.Marshal(map[string]any{"action": "jump", "answer": unitID})
	if err != nil {
		return nil, fmt.Errorf("encode Runtime jump action: %w", err)
	}
	raw, err = addActionMetadata(raw, taskInstanceID, "", "", time.Time{})
	if err != nil {
		return nil, fmt.Errorf("add Runtime task idempotency metadata: %w", err)
	}
	raw, err = addActionTimestamp(raw, now)
	if err != nil {
		return nil, fmt.Errorf("timestamp Runtime jump action: %w", err)
	}
	updated := append(append([]json.RawMessage(nil), a.journals[key]...), raw)
	if err := a.saveJournal(sessionID, courseID, updated); err != nil {
		restored, _, restoreErr := a.restoreFromJournal(sessionID, courseID, a.journals[key])
		if restoreErr == nil {
			a.sessions[key] = restored
		}
		return nil, fmt.Errorf("persist Runtime task launch: %w", err)
	}
	a.journals[key] = updated
	session.LastSeen = now
	if err := a.syncLearningRuntimeEvents(sessionID, courseID, updated, session.Runtime); err != nil {
		// The action journal remains authoritative; telemetry is retried on the
		// next ordinary learning request, matching handleLearning semantics.
		log.Printf("sync adaptive task Runtime telemetry session=%q course=%q: %v", sessionID, courseID, err)
	}
	if err := a.syncLearningEvidenceObservations(ctx, sessionID, session.Runtime); err != nil {
		// Evidence projection is likewise retried by the next learning request.
		log.Printf("sync adaptive task EvidenceObservations session=%q course=%q: %v", sessionID, courseID, err)
	}
	return learningRuntimeResponseWithTaskInstance(courseID, session.Runtime, taskInstanceID, exerciseID, unitID)
}

func learningRuntimeResponseWithTaskInstance(courseID string, rt *learningruntime.LearningRuntime, taskInstanceID, exerciseID, unitID string) (json.RawMessage, error) {
	body, err := learningRuntimeResponse(courseID, rt)
	if err != nil {
		return nil, err
	}
	var response map[string]any
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode LearningRuntime response: %w", err)
	}
	response["task_instance_id"] = taskInstanceID
	response["task_exercise_id"] = exerciseID
	response["task_unit_id"] = unitID
	encoded, err := json.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("encode LearningRuntime response with TaskInstance: %w", err)
	}
	return encoded, nil
}

func exerciseUnitID(rt *learningruntime.LearningRuntime, exerciseID string) (string, error) {
	if rt == nil {
		return "", fmt.Errorf("LearningRuntime is nil")
	}
	var match string
	for _, unit := range rt.Course.Course.Units {
		if unit.Exercise == nil || *unit.Exercise != exerciseID {
			continue
		}
		if match != "" {
			return "", fmt.Errorf("exercise %q is mapped to more than one course unit", exerciseID)
		}
		match = unit.ID
	}
	if match == "" {
		return "", fmt.Errorf("exercise %q is not present in the published course", exerciseID)
	}
	return match, nil
}

func journalRequestTarget(actions []json.RawMessage, requestID string) (string, bool) {
	for _, raw := range actions {
		var action struct {
			ClientRequestID string `json:"clientRequestId"`
			Action          string `json:"action"`
			Answer          string `json:"answer"`
		}
		if json.Unmarshal(raw, &action) == nil && action.ClientRequestID == requestID {
			if action.Action == "jump" {
				return action.Answer, true
			}
			return "", true
		}
	}
	return "", false
}

func learningRuntimeResponse(courseID string, rt *learningruntime.LearningRuntime) (json.RawMessage, error) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/learning/"+courseID, nil)
	httpapi.NewLearningHandler(rt).Handle(recorder, request)
	if recorder.Code != http.StatusOK {
		return nil, fmt.Errorf("LearningRuntime response returned HTTP %d: %s", recorder.Code, strings.TrimSpace(recorder.Body.String()))
	}
	body := append(json.RawMessage(nil), recorder.Body.Bytes()...)
	if !json.Valid(body) {
		return nil, fmt.Errorf("LearningRuntime response is not valid JSON")
	}
	return body, nil
}
