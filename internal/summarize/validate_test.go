package summarize

import (
	"testing"

	"webresearch-cli-go/internal/types"
)

func TestParseAndValidateSummaryAcceptsGroundedEvidence(t *testing.T) {
	chunks := []ContentChunk{
		{ID: "chunk-1", Text: "Nakadi subscription API uses /subscriptions/{subscription_id}/events."},
	}

	raw := `{
  "answer": "Use the subscription endpoint for consumption.",
  "status": "answered",
  "confidence": "high",
  "evidence": [
    {"quote": "Nakadi subscription API uses /subscriptions/{subscription_id}/events.", "chunk_id": "chunk-1"}
  ],
  "uncertainties": []
}`

	summary, err := ParseAndValidateSummary(raw, chunks)
	if err != nil {
		t.Fatalf("expected valid summary, got error: %v", err)
	}
	if summary.Status != types.SummaryStatusAnswered {
		t.Fatalf("unexpected status: %s", summary.Status)
	}
	if len(summary.Evidence) != 1 {
		t.Fatalf("expected one evidence item, got %d", len(summary.Evidence))
	}
}

func TestParseAndValidateSummaryRejectsUngroundedEvidence(t *testing.T) {
	chunks := []ContentChunk{{ID: "chunk-1", Text: "Only this sentence is available."}}
	raw := `{
  "answer": "Some answer",
  "status": "answered",
  "confidence": "medium",
  "evidence": [
    {"quote": "This quote is not in the chunk.", "chunk_id": "chunk-1"}
  ],
  "uncertainties": []
}`

	_, err := ParseAndValidateSummary(raw, chunks)
	if err == nil {
		t.Fatalf("expected error for ungrounded evidence")
	}
}
