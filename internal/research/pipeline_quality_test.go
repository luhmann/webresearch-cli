package research

import (
	"testing"

	"webresearch-cli-go/internal/types"
)

func TestLowYieldDomainsDemotesRepeatedNotFound(t *testing.T) {
	quality := map[string]*domainQuality{
		"docs.example.com": {
			Answered: 0,
			Partial:  0,
			NotFound: 3,
			Fallback: 1,
		},
		"nakadi.io": {
			Answered: 2,
			Partial:  1,
			NotFound: 0,
		},
	}

	demoted := lowYieldDomains(quality)
	if len(demoted) != 1 {
		t.Fatalf("expected one demoted domain, got %d (%v)", len(demoted), demoted)
	}
	if demoted[0] != "docs.example.com" {
		t.Fatalf("unexpected demoted domain: %v", demoted)
	}
}

func TestHasSufficientCoverageRequiresDiverseHighConfidenceAnswers(t *testing.T) {
	processed := []types.ProcessedResult{
		{URL: "https://nakadi.io/manual.html", Status: types.SummaryStatusAnswered, Confidence: types.SummaryConfidenceHigh},
		{URL: "https://github.com/zalando/nakadi", Status: types.SummaryStatusAnswered, Confidence: types.SummaryConfidenceMedium},
		{URL: "https://zalando-nakadi.github.io/nakadi-manual/", Status: types.SummaryStatusAnswered, Confidence: types.SummaryConfidenceHigh},
	}

	if !hasSufficientCoverage(processed) {
		t.Fatalf("expected sufficient coverage")
	}
}
