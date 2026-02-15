package research

import (
	"strings"
	"testing"

	"webresearch-cli-go/internal/types"
)

func TestGenerateFollowUpQueriesProducesConciseTemplates(t *testing.T) {
	processed := []types.ProcessedResult{
		{
			Title:         "Consuming events with subscriptions",
			Status:        types.SummaryStatusPartial,
			Uncertainties: []string{"No Kotlin-specific code examples are provided in the documentation."},
		},
	}
	already := map[string]struct{}{"nakadi kotlin consumption": {}}

	followups := GenerateFollowUpQueries("nakadi kotlin consumption", "nakadi kotlin consumption", processed, already, 4)
	if len(followups) == 0 {
		t.Fatalf("expected follow-up query")
	}

	for _, followup := range followups {
		if len([]rune(followup)) > maxFollowupQueryChars {
			t.Fatalf("follow-up exceeds max length: %q", followup)
		}
		if strings.Contains(strings.ToLower(followup), "no kotlin-specific code examples") {
			t.Fatalf("follow-up should not include full uncertainty sentence: %q", followup)
		}
	}
}

func TestGenerateFollowUpQueriesDedupesByTokenSignature(t *testing.T) {
	processed := []types.ProcessedResult{
		{
			Status:        types.SummaryStatusPartial,
			Uncertainties: []string{"Need API reference", "Need reference API"},
		},
	}
	already := map[string]struct{}{}

	followups := GenerateFollowUpQueries("nakadi api", "nakadi api", processed, already, 6)
	if len(followups) == 0 {
		t.Fatalf("expected follow-up query")
	}

	signatures := map[string]struct{}{}
	for _, query := range followups {
		sig := querySignature(normalizeQuery(query))
		if _, exists := signatures[sig]; exists {
			t.Fatalf("duplicate signature generated for query %q", query)
		}
		signatures[sig] = struct{}{}
	}
}
