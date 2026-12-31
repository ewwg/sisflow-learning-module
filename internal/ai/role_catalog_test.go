package ai

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestPostgresRoleCatalogResolvesDynamicRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(roleCatalogSelect)).
		WithArgs("analyst").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "name", "description", "chat_instructions", "governance_instructions"}).
			AddRow("analyst", "Аналитик", "Роль анализа данных.", "Ты анализируешь данные.", "Работай только с назначенным отчётом."))

	got, err := NewPostgresRoleCatalog(db).ResolveRole(context.Background(), " ANALYST ", "curator")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != Role("analyst") || got.Title != "Аналитик" || got.Description != "Роль анализа данных." ||
		got.ChatInstructions != "Ты анализируешь данные." ||
		got.GovernanceInstructions != "Работай только с назначенным отчётом." || got.Authority != "role" {
		t.Fatalf("unexpected role context: %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresRoleCatalogFailsClosedForUnknownRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(roleCatalogSelect)).
		WithArgs("missing").WillReturnError(sql.ErrNoRows)
	_, err = NewPostgresRoleCatalog(db).ResolveRole(context.Background(), "missing", "curator")
	if err == nil {
		t.Fatal("expected catalog lookup error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresRoleCatalogUsesCurrentRoleWhenRequestIsEmpty(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(roleCatalogSelect)).
		WithArgs("trainer").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "name", "description", "chat_instructions", "governance_instructions"}).
			AddRow("trainer", "Тренер", "Роль тренера.", "Обучай.", ""))
	got, err := NewPostgresRoleCatalog(db).ResolveRole(context.Background(), "", "trainer")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != RoleTrainer {
		t.Fatalf("role=%q", got.ID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPromptStoreSeparatesChatAndGovernanceInstructions(t *testing.T) {
	store := NewPromptStore("")
	role := RoleContext{
		ID: Role("analyst"), Title: "Аналитик", Description: "Роль анализа данных.",
		ChatInstructions:       "CHAT_ONLY_SENTINEL",
		GovernanceInstructions: "GOVERNANCE_ONLY_SENTINEL",
	}
	chat, err := store.ChatRoleContext(role)
	if err != nil {
		t.Fatal(err)
	}
	governance, err := store.GovernanceRoleContext(role)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(chat, "CHAT_ONLY_SENTINEL") || strings.Contains(chat, "GOVERNANCE_ONLY_SENTINEL") {
		t.Fatalf("chat prompt contains wrong instructions: %q", chat)
	}
	if !strings.Contains(governance, "GOVERNANCE_ONLY_SENTINEL") || strings.Contains(governance, "CHAT_ONLY_SENTINEL") {
		t.Fatalf("Governance prompt contains wrong instructions: %q", governance)
	}
	if !strings.Contains(chat, "Роль анализа данных.") || !strings.Contains(governance, "Роль анализа данных.") {
		t.Fatal("role identity description must be present in both contexts")
	}
}

func TestGovernancePromptAllowsDynamicRoleWithoutGovernanceInstructions(t *testing.T) {
	prompt, err := NewPromptStore("").GovernanceRoleContext(RoleContext{
		ID: Role("new_role"), Title: "Новая роль", ChatInstructions: "CHAT_ONLY_SENTINEL",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "Новая роль") || strings.Contains(prompt, "CHAT_ONLY_SENTINEL") {
		t.Fatalf("unexpected Governance prompt: %q", prompt)
	}
}

func TestOwnerGovernanceContextAlwaysContainsImmutableContract(t *testing.T) {
	store := NewPromptStore("")
	prompt, err := store.GovernanceRoleContext(RoleContext{
		ID: RoleOwner, Title: "Владелец",
		GovernanceInstructions: "custom runtime owner Governance instructions",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"custom runtime owner Governance instructions",
		"Обязательный порядок Governance-делегирования",
		"`decide_analysis`",
		"`analysis.approved`",
		"Не передавай `analysis.approved` через `advance_process.context`",
		"директиву только на узле `directive`",
	} {
		if !strings.Contains(prompt, required) {
			t.Errorf("Owner Governance context is missing %q", required)
		}
	}
}

func TestOwnerChatContextIncludesDelegationCapabilityButNotGovernanceOnlyContract(t *testing.T) {
	store := NewPromptStore("")
	chat, err := store.ChatRoleContext(RoleContext{
		ID: RoleOwner, Title: "Владелец", ChatInstructions: "CHAT_ONLY_SENTINEL",
		GovernanceInstructions: "GOVERNANCE_ONLY_SENTINEL",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(chat, "CHAT_ONLY_SENTINEL") || strings.Contains(chat, "GOVERNANCE_ONLY_SENTINEL") || strings.Contains(chat, "context_equals") {
		t.Fatalf("Owner chat context contains Governance-only instructions: %q", chat)
	}
	for _, required := range []string{"governance_execute", "Не отвечай, что у тебя нет инструмента", "assigned_to", "user_dialogue"} {
		if !strings.Contains(chat, required) {
			t.Errorf("Owner chat context is missing delegation instruction %q", required)
		}
	}
}

func TestLegacyOwnerPromptRetainsMandatoryGovernanceInstructions(t *testing.T) {
	prompt, err := NewPromptStore("").Role(RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"Обязательный порядок Governance-делегирования", "`decide_analysis`", "`analysis.approved`", "Не передавай `analysis.approved` через `advance_process.context`"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("legacy Owner prompt is missing mandatory instruction %q", required)
		}
	}
}

func TestChatRoleRuntimeOverrideDoesNotReceiveOwnerGovernanceContract(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "owner.md"), []byte("custom Owner chat instructions"), 0600); err != nil {
		t.Fatal(err)
	}
	prompt, err := NewPromptStore(dir).ChatRole(RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "custom Owner chat instructions") {
		t.Fatalf("runtime Owner chat prompt was not retained: %q", prompt)
	}
	if strings.Contains(prompt, "Обязательный порядок Governance-делегирования") || strings.Contains(prompt, "context_equals") {
		t.Fatalf("Governance-only instructions leaked into Owner chat: %q", prompt)
	}
}

func TestPostgresRoleCatalogResolvesOwnerIdentityWithoutAuthority(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(regexp.QuoteMeta(roleCatalogSelect)).
		WithArgs("owner").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "name", "description", "chat_instructions", "governance_instructions"}).
			AddRow("owner", "Owner", "Autonomous AI Owner", "Chat instructions", "Governance instructions"))
	got, err := NewPostgresRoleCatalog(db).ResolveRole(context.Background(), "owner", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != RoleOwner || got.Authority != "role" {
		t.Fatalf("role catalog granted Governance authority from identity: %#v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
