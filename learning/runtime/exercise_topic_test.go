package runtime

import "testing"

func TestEvaluatePreservesCanonicalTopicID(t *testing.T) {
	ex := Exercise{ID: "ex-a-line", Type: "single_choice", Operation: "identify_features", TopicID: "1", CorrectAnswer: "a"}
	got, err := Evaluate(ex, "answer", "a")
	if err != nil {
		t.Fatal(err)
	}
	if got.TopicID != "1" {
		t.Fatalf("topic_id = %q, want %q", got.TopicID, "1")
	}
	if got.Operation != "identify_features" {
		t.Fatalf("operation = %q", got.Operation)
	}
}
