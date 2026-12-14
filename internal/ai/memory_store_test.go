package ai

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMemoryStoreSearchWithModelScopesVectorSpace(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mock.ExpectQuery("(?s)SELECT m.id::text,m.memory_type,m.content.*embedding_model=\\$2.*e.embedding <=> \\$3::vector LIMIT \\$4").
		WithArgs("local-user", "openai/text-embedding-3-small", sqlmock.AnyArg(), 8).
		WillReturnRows(sqlmock.NewRows([]string{"id", "memory_type", "content", "importance", "confidence", "created_at"}).
			AddRow("memory-1", "fact", "Изучает силуэты", 3, 0.9, "2026-12-09 10:00:00+00"))

	found, mode, err := (&MemoryStore{DB: db}).SearchWithModel(context.Background(), "local-user", "силуэты", make([]float64, 1536), "openai/text-embedding-3-small", 8)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "pgvector" || len(found) != 1 || found[0].ID != "memory-1" {
		t.Fatalf("unexpected result: mode=%q found=%+v", mode, found)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryStoreDoesNotCompareVectorsWithoutModelIdentity(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(`(?s)WITH q AS \(.*to_tsvector.*`).
		WithArgs("local-user", "силуэты", 8, "russian").
		WillReturnRows(sqlmock.NewRows([]string{"id", "memory_type", "content", "importance", "confidence", "created_at"}).
			AddRow("memory-2", "fact", "Изучает силуэты", 3, 0.9, "2026-12-09 10:00:00+00"))
	found, mode, err := (&MemoryStore{DB: db}).SearchWithModel(context.Background(), "local-user", "силуэты", make([]float64, 1536), "", 8)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "full_text_russian_or" || len(found) != 1 || found[0].ID != "memory-2" {
		t.Fatalf("expected lexical retrieval without model identity: mode=%q found=%+v", mode, found)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
