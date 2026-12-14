package governance

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestGraphStoreSaveDraftIsTransactionalAndAudited(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	graph := sampleWorkflow()
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	doc := Document{ContractVersion: ContractVersion, GraphType: GraphWorkflow, ID: graph.ID, Version: graph.Version, Definition: raw}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.governance_graph_definitions")+".*").WithArgs(GraphWorkflow, graph.ID, graph.Version, ContractVersion, sqlmock.AnyArg(), sqlmock.AnyArg(), "local-user").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.governance_graph_events")+".*").WithArgs(GraphWorkflow, graph.ID, graph.Version, "local-user", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := NewGraphStore(db).SaveDraft(context.Background(), doc, ""); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGraphStorePublishIsTransactional(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	graph := sampleWorkflow()
	raw, err := json.Marshal(Document{ContractVersion: ContractVersion, GraphType: GraphWorkflow, ID: graph.ID, Version: graph.Version, Definition: mustJSONForTest(t, graph)})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT status,definition FROM public.governance_graph_definitions")+".*").WithArgs(GraphWorkflow, graph.ID, graph.Version).WillReturnRows(sqlmock.NewRows([]string{"status", "definition"}).AddRow("draft", raw))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE public.governance_graph_definitions SET status='published'")+".*").WithArgs(GraphWorkflow, graph.ID, graph.Version, "owner").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.governance_graph_events")+".*").WithArgs(GraphWorkflow, graph.ID, graph.Version, "owner").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := NewGraphStore(db).Publish(context.Background(), GraphWorkflow, graph.ID, graph.Version, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func mustJSONForTest(t *testing.T, value any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
