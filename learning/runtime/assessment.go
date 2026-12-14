package runtime

import (
    "sort"
    "strings"
)

type MasteryLevel string

const (
    MasteryNotAssessed MasteryLevel = "not_assessed"
    MasteryIntroduced  MasteryLevel = "introduced"
    MasteryDeveloping  MasteryLevel = "developing"
    MasteryProficient  MasteryLevel = "proficient"
    MasteryMastered    MasteryLevel = "mastered"
)
type SkillAssessment struct {
    Skill         string                `json:"skill"`
    Status        string                `json:"status"`
    Operations    []OperationAssessment `json:"operations"`
    TotalAttempts int                   `json:"totalAttempts"`
    TotalCorrect  int                   `json:"totalCorrect"`
}
type OperationAssessment struct {
    Skill          string       `json:"skill,omitempty"`
    Operation      string       `json:"operation"`
    Level          MasteryLevel `json:"level"`
    Attempts       int          `json:"attempts"`
    Correct        int          `json:"correct"`
    Incorrect      int          `json:"incorrect"`
    Accuracy       float64      `json:"accuracy"`
    ExerciseCount  int          `json:"exerciseCount"`
    Recommendation string       `json:"recommendation"`
}



type AssessmentSnapshot struct {
    Operations    []OperationAssessment `json:"operations"`
    Skills        []SkillAssessment     `json:"skills"`
    TotalAttempts int                   `json:"totalAttempts"`
    TotalCorrect  int                   `json:"totalCorrect"`
}

type assessmentAggregate struct {
    attempts  int
    correct   int
    exercises map[string]struct{}
}

// BuildAssessment derives a conservative view of demonstrated operations.
// Results are grouped by both skill and operation so identical operations
// belonging to different skills are never merged.
// Events without a skill are retained in the legacy Operations view.
func BuildAssessment(events []Event) AssessmentSnapshot {
    byPair := make(map[string]*assessmentAggregate)

    snapshot := AssessmentSnapshot{
        Operations: make([]OperationAssessment, 0),
        Skills:     make([]SkillAssessment, 0),
    }

    for _, event := range events {
        if event.Type != "answer_submitted" || event.Payload == nil {
            continue
        }

        skill, _ := event.Payload["skill"].(string)
        operation, _ := event.Payload["operation"].(string)
        exerciseID, _ := event.Payload["exerciseId"].(string)
        correct, ok := event.Payload["correct"].(bool)

        if operation == "" || !ok {
            continue
        }

        key := skill + "\x00" + operation

        a := byPair[key]
        if a == nil {
            a = &assessmentAggregate{
                exercises: make(map[string]struct{}),
            }
            byPair[key] = a
        }

        a.attempts++
        snapshot.TotalAttempts++

        if correct {
            a.correct++
            snapshot.TotalCorrect++
        }

        if exerciseID != "" {
            a.exercises[exerciseID] = struct{}{}
        }
    }

    bySkill := make(map[string][]OperationAssessment)

    for key, a := range byPair {
        separator := strings.IndexByte(key, 0)

        skill := key[:separator]
        operation := key[separator+1:]

        assessment := assessOperation(skill, operation, a)

        snapshot.Operations = append(
            snapshot.Operations,
            assessment,
        )

        if skill != "" {
            bySkill[skill] = append(
                bySkill[skill],
                assessment,
            )
        }
    }

    sort.Slice(snapshot.Operations, func(i, j int) bool {
        if snapshot.Operations[i].Skill != snapshot.Operations[j].Skill {
            return snapshot.Operations[i].Skill <
                snapshot.Operations[j].Skill
        }

        return snapshot.Operations[i].Operation <
            snapshot.Operations[j].Operation
    })

    for skill, operations := range bySkill {
        result := SkillAssessment{
            Skill:      skill,
            Status:     "assessed",
            Operations: operations,
        }

        for _, operation := range operations {
            result.TotalAttempts += operation.Attempts
            result.TotalCorrect += operation.Correct
        }

        sort.Slice(result.Operations, func(i, j int) bool {
            return result.Operations[i].Operation <
                result.Operations[j].Operation
        })

        snapshot.Skills = append(
            snapshot.Skills,
            result,
        )
    }

    sort.Slice(snapshot.Skills, func(i, j int) bool {
        return snapshot.Skills[i].Skill <
            snapshot.Skills[j].Skill
    })

    return snapshot
}

func assessOperation(
    skill string,
    operation string,
    a *assessmentAggregate,
) OperationAssessment {

    accuracy := 0.0

    if a.attempts > 0 {
        accuracy = float64(a.correct) /
            float64(a.attempts)
    }

    level := MasteryIntroduced
    recommendation := "repeat_with_new_examples"

    // Developing:
    // at least two successful answers and accuracy >= 50%.
    if a.correct >= 2 && accuracy >= 0.5 {
        level = MasteryDeveloping
        recommendation = "continue_practice"
    }

    // Proficient:
    // at least three attempts, two correct answers,
    // accuracy >= 80%, and at least two distinct exercises.
    if a.attempts >= 3 &&
        a.correct >= 2 &&
        accuracy >= 0.8 &&
        len(a.exercises) >= 2 {

        level = MasteryProficient
        recommendation = "check_transfer"
    }

    return OperationAssessment{
        Skill:          skill,
        Operation:      operation,
        Level:          level,
        Attempts:       a.attempts,
        Correct:        a.correct,
        Incorrect:      a.attempts - a.correct,
        Accuracy:       accuracy,
        ExerciseCount:  len(a.exercises),
        Recommendation: recommendation,
    }
}

// BuildAssessmentForSkills builds a complete assessment,
// including skills that have no answer events yet.
func BuildAssessmentForSkills(
    events []Event,
    skillIDs []string,
) AssessmentSnapshot {

    snapshot := BuildAssessment(events)

    existing := make(map[string]bool, len(snapshot.Skills))

    for i := range snapshot.Skills {
        snapshot.Skills[i].Status = "assessed"
        existing[snapshot.Skills[i].Skill] = true
    }

    for _, skillID := range skillIDs {
        if skillID == "" || existing[skillID] {
            continue
        }

        snapshot.Skills = append(
            snapshot.Skills,
            SkillAssessment{
                Skill:      skillID,
                Status:     "not_assessed",
                Operations: []OperationAssessment{},
            },
        )

        existing[skillID] = true
    }

    sort.Slice(snapshot.Skills, func(i, j int) bool {
        return snapshot.Skills[i].Skill <
            snapshot.Skills[j].Skill
    })

    return snapshot
}