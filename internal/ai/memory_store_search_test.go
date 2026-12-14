package ai

import "testing"

func TestMergeMemoryResultsPrioritizesFullTextAndDeduplicates(t *testing.T) {
	fts := []Memory{
		{ID: "learning-1", Type: "experience", Content: "точное совпадение темы"},
		{ID: "shared", Type: "fact", Content: "лексический результат"},
	}
	vector := []Memory{
		{ID: "shared", Type: "fact", Content: "тот же результат из pgvector"},
		{ID: "semantic-1", Type: "experience", Content: "семантически близкая запись"},
	}

	got := mergeMemoryResults(fts, vector, 8)
	if len(got) != 3 {
		t.Fatalf("got %d memories, want 3", len(got))
	}
	if got[0].ID != "learning-1" || got[1].ID != "shared" || got[2].ID != "semantic-1" {
		t.Fatalf("unexpected merged order: %#v", got)
	}
}

func TestMergeMemoryResultsRespectsLimit(t *testing.T) {
	preferred := []Memory{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	fallback := []Memory{{ID: "d"}}
	got := mergeMemoryResults(preferred, fallback, 2)
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("unexpected limited result: %#v", got)
	}
}
