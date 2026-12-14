package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAIRoleAdminListsRoles(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT role_id,name,description,permissions,is_system,enabled,is_user_facing,created_at,updated_at FROM public.ai_roles").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "name", "description", "permissions", "is_system", "enabled", "is_user_facing", "created_at", "updated_at"}).
			AddRow("analyst", "Аналитик", "Анализирует данные", []byte(`["read_data"]`), false, true, true, time.Now(), time.Now()))
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/ai/admin/roles", nil)
	(&AIRoleAdminHandler{DB: db}).ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"id":"analyst"`) {
		t.Fatalf("unexpected response: %s", rr.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAIRoleAdminRejectsInvalidPermissionShape(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/ai/admin/roles", strings.NewReader(`{"id":"analyst","name":"Аналитик","permissions":{}}`))
	(&AIRoleAdminHandler{DB: db}).ServeHTTP(rr, req)
	if rr.Code != 400 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAIRoleAdminUnavailableWithoutDatabase(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/ai/admin/roles", nil)
	(&AIRoleAdminHandler{}).ServeHTTP(rr, req)
	if rr.Code != 503 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestAIRoleCatalogExposesOnlyActiveRoleIdentity(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT role_id,name,enabled FROM public.ai_roles WHERE enabled=true AND is_user_facing=true").
		WillReturnRows(sqlmock.NewRows([]string{"role_id", "name", "enabled"}).AddRow("analyst", "Аналитик", true))
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/ai/roles", nil)
	(&AIRoleCatalogHandler{DB: db}).ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "permissions") || strings.Contains(rr.Body.String(), "description") {
		t.Fatalf("private role configuration leaked: %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"id":"analyst"`) {
		t.Fatalf("unexpected response: %s", rr.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
