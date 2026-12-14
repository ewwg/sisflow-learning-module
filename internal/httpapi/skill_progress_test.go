package httpapi

import (
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAssessCanonicalLevel(t *testing.T) {
	cases := []struct {
		name                               string
		attempts, correct, exercises, days int
		want                               string
	}{
		{"not assessed", 0, 0, 0, 0, "not_assessed"},
		{"single success is introduced", 1, 1, 1, 1, "introduced"},
		{"developing", 2, 2, 1, 1, "developing"},
		{"proficient requires varied exercises", 3, 3, 2, 1, "proficient"},
		{"not proficient on one exercise", 3, 3, 1, 1, "developing"},
		{"mastered requires transfer evidence", 5, 5, 3, 2, "mastered"},
		{"not mastered on one day", 5, 5, 3, 1, "proficient"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := assessCanonicalLevel(tc.attempts, tc.correct, tc.exercises, tc.days); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoadCanonicalSkillCatalogIncludesUnmappedSkills(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create mock database: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`
		SELECT sk.id::text, sk.code, sk.name, COALESCE(sk.description, '')
		FROM public.skills sk
		ORDER BY sk.name, sk.id`)).WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name", "description"}).
		AddRow("1", "mapped", "Mapped skill", "Mapped description").
		AddRow("2", "unmapped", "Unmapped skill", "No curriculum links"))

	topicMap := []canonicalTopic{{Skills: []canonicalSkill{{
		ID: "1", Code: "mapped", Name: "Mapped skill", Level: "developing", Status: "in_progress",
		Operations: []canonicalOperation{{ID: "10", Code: "identify", Name: "Identify", Level: "developing"}},
	}}}}
	got, err := loadCanonicalSkillCatalog(db, topicMap)
	if err != nil {
		t.Fatalf("load canonical Skill catalog: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d skills, want complete catalog of 2", len(got))
	}
	if got[0].ID != "1" || got[0].Level != "developing" || len(got[0].Operations) != 1 {
		t.Fatalf("mapped skill progress was not preserved: %#v", got[0])
	}
	if got[1].ID != "2" || got[1].Level != "not_assessed" || got[1].Status != "not_assessed" {
		t.Fatalf("unmapped skill should remain visible and not assessed: %#v", got[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet database expectations: %v", err)
	}
}
