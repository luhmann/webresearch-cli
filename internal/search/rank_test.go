package search

import (
	"testing"

	"webresearch-cli-go/internal/types"
)

func TestPostProcessResultsCanonicalizesAndDeduplicates(t *testing.T) {
	input := []types.SearchResult{
		{Title: "A", URL: "https://example.com/docs/?utm_source=test#section"},
		{Title: "B", URL: "https://www.example.com/docs"},
	}

	output := PostProcessResults(input, PostProcessOptions{})
	if len(output) != 1 {
		t.Fatalf("expected 1 result after dedupe, got %d", len(output))
	}
	if output[0].URL != "https://example.com/docs" {
		t.Fatalf("unexpected canonical URL: %s", output[0].URL)
	}
}

func TestPostProcessResultsAppliesSiteFilters(t *testing.T) {
	input := []types.SearchResult{
		{Title: "A", URL: "https://nakadi.io/manual.html"},
		{Title: "B", URL: "https://github.com/zalando-nakadi/fahrschein"},
		{Title: "C", URL: "https://docs.oracle.com/en/java/"},
	}

	output := PostProcessResults(input, PostProcessOptions{
		IncludeSites: []string{"github.com", "nakadi.io"},
		ExcludeSites: []string{"nakadi.io"},
	})

	if len(output) != 1 {
		t.Fatalf("expected 1 filtered result, got %d", len(output))
	}
	if output[0].URL != "https://github.com/zalando-nakadi/fahrschein" {
		t.Fatalf("unexpected filtered URL: %s", output[0].URL)
	}
}

func TestPostProcessResultsDiversifiesDomains(t *testing.T) {
	input := []types.SearchResult{
		{Title: "A1", URL: "https://a.example.com/1"},
		{Title: "A2", URL: "https://a.example.com/2"},
		{Title: "B1", URL: "https://b.example.com/1"},
		{Title: "C1", URL: "https://c.example.com/1"},
	}

	output := PostProcessResults(input, PostProcessOptions{})
	if len(output) != 4 {
		t.Fatalf("expected 4 results, got %d", len(output))
	}

	expected := []string{
		"https://a.example.com/1",
		"https://b.example.com/1",
		"https://c.example.com/1",
		"https://a.example.com/2",
	}

	for i, want := range expected {
		if output[i].URL != want {
			t.Fatalf("unexpected URL at index %d: got %s want %s", i, output[i].URL, want)
		}
	}
}

func TestPostProcessResultsAppliesAuthorityAndDemotionRanking(t *testing.T) {
	input := []types.SearchResult{
		{Title: "Generic", URL: "https://random.example.net/page"},
		{Title: "Official", URL: "https://nakadi.io/manual.html"},
		{Title: "Demoted", URL: "https://lowvalue.example.org/info"},
	}

	output := PostProcessResults(input, PostProcessOptions{
		PreferredSites: []string{"nakadi.io"},
		DemoteSites:    []string{"lowvalue.example.org"},
	})
	if len(output) != 3 {
		t.Fatalf("expected 3 results, got %d", len(output))
	}
	if output[0].URL != "https://nakadi.io/manual.html" {
		t.Fatalf("expected preferred site first, got %s", output[0].URL)
	}
	if output[2].URL != "https://lowvalue.example.org/info" {
		t.Fatalf("expected demoted site last, got %s", output[2].URL)
	}
}
