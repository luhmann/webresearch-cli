package research

import (
	"fmt"
	"strings"
	"testing"

	"webresearch-cli-go/internal/search"
	"webresearch-cli-go/internal/types"
)

type mockSearchClient struct {
	responses map[string][]types.SearchResult
	calls     []string
}

func (m *mockSearchClient) Search(query string, count int, opts search.Options) ([]types.SearchResult, error) {
	result, err := m.SearchWithResult(query, count, opts)
	if err != nil {
		return nil, err
	}
	return result.URLResults, nil
}

func (m *mockSearchClient) SearchWithResult(query string, count int, _ search.Options) (search.Result, error) {
	m.calls = append(m.calls, query)
	if results, exists := m.responses[query]; exists {
		return search.Result{Provider: search.ProviderBrave, URLResults: results}, nil
	}
	if results, exists := m.responses["*"]; exists {
		return search.Result{Provider: search.ProviderBrave, URLResults: results}, nil
	}
	return search.Result{Provider: search.ProviderBrave}, nil
}

type mockFetchClient struct {
	content map[string]string
}

func (m *mockFetchClient) Fetch(urlStr string) (string, error) {
	if content, exists := m.content[urlStr]; exists {
		return content, nil
	}
	return "", fmt.Errorf("missing mocked content for %s", urlStr)
}

type mockSummarizeClient struct {
	responses map[string]types.SummaryResult
	errors    map[string]error
}

func (m *mockSummarizeClient) Summarize(query string, pageContent string, explicitKey string) (types.SummaryResult, error) {
	if err, exists := m.errors[pageContent]; exists {
		return types.SummaryResult{}, err
	}
	if result, exists := m.responses[pageContent]; exists {
		return result, nil
	}
	return types.SummaryResult{
		Answer:       "default summary",
		Status:       types.SummaryStatusPartial,
		Confidence:   types.SummaryConfidenceLow,
		FallbackUsed: false,
	}, nil
}

func TestPipelineInvestigateModeWithMockedBraveAndAnthropic(t *testing.T) {
	rootQuery := "nakadi kotlin consumption"

	searchClient := &mockSearchClient{responses: map[string][]types.SearchResult{
		rootQuery: {
			{Title: "A", URL: "https://docs.example.com/guide?utm_source=test"},
			{Title: "A duplicate", URL: "https://docs.example.com/guide"},
			{Title: "B", URL: "https://api.example.org/subscriptions"},
		},
		"*": {
			{Title: "C", URL: "https://nakadi.io/manual.html"},
		},
	}}

	fetchClient := &mockFetchClient{content: map[string]string{
		"https://docs.example.com/guide":        "content-guide",
		"https://api.example.org/subscriptions": "content-api",
		"https://nakadi.io/manual.html":         "content-followup",
	}}

	summarizeClient := &mockSummarizeClient{responses: map[string]types.SummaryResult{
		"content-guide": {
			Answer:        "Need more details.",
			Status:        types.SummaryStatusPartial,
			Confidence:    types.SummaryConfidenceMedium,
			Uncertainties: []string{"missing commit timeout details"},
		},
		"content-api": {
			Answer:       "Subscription endpoint exists.",
			Status:       types.SummaryStatusAnswered,
			Confidence:   types.SummaryConfidenceHigh,
			Evidence:     []types.Evidence{{Quote: "endpoint", ChunkID: "chunk-1"}},
			FallbackUsed: false,
		},
		"content-followup": {
			Answer:       "Commit timeout defaults to 60 seconds.",
			Status:       types.SummaryStatusAnswered,
			Confidence:   types.SummaryConfidenceHigh,
			Evidence:     []types.Evidence{{Quote: "60 seconds", ChunkID: "chunk-1"}},
			FallbackUsed: false,
		},
	}}

	pipeline := NewPipeline(searchClient, fetchClient, summarizeClient)
	result, err := pipeline.Run(RunOptions{
		Mode:          ModeInvestigate,
		Query:         rootQuery,
		Results:       3,
		RoundResults:  2,
		MaxRounds:     2,
		TimeBudgetSec: 30,
		SearchOptions: search.Options{Provider: search.ProviderBrave, BraveKey: "test-brave"},
		AnthropicKey:  "test-anthropic",
	})
	if err != nil {
		t.Fatalf("unexpected pipeline error: %v", err)
	}

	if result.Stats.RoundsExecuted != 2 {
		t.Fatalf("expected 2 rounds, got %d", result.Stats.RoundsExecuted)
	}
	if result.Stats.ResultsDeduped == 0 {
		t.Fatalf("expected dedupe to occur")
	}
	if len(result.Stats.FollowupQueries) == 0 {
		t.Fatalf("expected follow-up queries")
	}

	foundRound2 := false
	for _, item := range result.Processed {
		if item.Round == 2 {
			foundRound2 = true
			break
		}
	}
	if !foundRound2 {
		t.Fatalf("expected at least one round-2 processed result")
	}

	if len(searchClient.calls) < 2 {
		t.Fatalf("expected at least two search calls, got %d", len(searchClient.calls))
	}

	followupCall := strings.TrimSpace(searchClient.calls[1])
	if followupCall == "" || strings.EqualFold(followupCall, rootQuery) {
		t.Fatalf("expected a distinct follow-up query, calls: %v", searchClient.calls)
	}
	if len([]rune(followupCall)) > maxFollowupQueryChars {
		t.Fatalf("expected concise follow-up query, got: %q", followupCall)
	}
}

func TestPipelineInvestigateModeEarlyStopsOnCoverage(t *testing.T) {
	query := "nakadi subscription kotlin"
	searchClient := &mockSearchClient{responses: map[string][]types.SearchResult{
		query: {
			{Title: "A", URL: "https://nakadi.io/manual.html"},
			{Title: "B", URL: "https://github.com/zalando/nakadi"},
			{Title: "C", URL: "https://zalando-nakadi.github.io/nakadi-manual/docs/using/consuming-events-hila.html"},
		},
		"*": {
			{Title: "ShouldNotBeUsed", URL: "https://example.org/unused"},
		},
	}}
	fetchClient := &mockFetchClient{content: map[string]string{
		"https://nakadi.io/manual.html":     "content-nakadi",
		"https://github.com/zalando/nakadi": "content-github",
		"https://zalando-nakadi.github.io/nakadi-manual/docs/using/consuming-events-hila.html": "content-manual",
	}}
	summarizeClient := &mockSummarizeClient{responses: map[string]types.SummaryResult{
		"content-nakadi": {Answer: "A", Status: types.SummaryStatusAnswered, Confidence: types.SummaryConfidenceHigh},
		"content-github": {Answer: "B", Status: types.SummaryStatusAnswered, Confidence: types.SummaryConfidenceMedium},
		"content-manual": {Answer: "C", Status: types.SummaryStatusAnswered, Confidence: types.SummaryConfidenceHigh},
	}}

	pipeline := NewPipeline(searchClient, fetchClient, summarizeClient)
	result, err := pipeline.Run(RunOptions{
		Mode:          ModeInvestigate,
		Query:         query,
		Results:       3,
		RoundResults:  3,
		MaxRounds:     3,
		TimeBudgetSec: 20,
		SearchOptions: search.Options{Provider: search.ProviderBrave, BraveKey: "test-brave"},
		AnthropicKey:  "test-anthropic",
	})
	if err != nil {
		t.Fatalf("unexpected pipeline error: %v", err)
	}
	if result.Stats.RoundsExecuted != 1 {
		t.Fatalf("expected early stop after 1 round, got %d", result.Stats.RoundsExecuted)
	}
	if len(searchClient.calls) != 1 {
		t.Fatalf("expected only one search call due to early stop, got %d", len(searchClient.calls))
	}
}

func TestPipelineStandardModeFallbackWhenAnthropicFails(t *testing.T) {
	query := "nakadi cursors"
	searchClient := &mockSearchClient{responses: map[string][]types.SearchResult{
		query: {
			{Title: "A", URL: "https://docs.example.com/cursors"},
		},
	}}
	fetchClient := &mockFetchClient{content: map[string]string{
		"https://docs.example.com/cursors": strings.Repeat("cursor details ", 200),
	}}
	summarizeClient := &mockSummarizeClient{errors: map[string]error{
		strings.Repeat("cursor details ", 200): fmt.Errorf("mocked anthropic outage"),
	}}

	pipeline := NewPipeline(searchClient, fetchClient, summarizeClient)
	result, err := pipeline.Run(RunOptions{
		Mode:          ModeStandard,
		Query:         query,
		Results:       2,
		TimeBudgetSec: 10,
		SearchOptions: search.Options{Provider: search.ProviderBrave, BraveKey: "test-brave"},
		AnthropicKey:  "test-anthropic",
	})
	if err != nil {
		t.Fatalf("unexpected pipeline error: %v", err)
	}

	if len(result.Processed) != 1 {
		t.Fatalf("expected one processed result, got %d", len(result.Processed))
	}
	if !result.Processed[0].FallbackUsed {
		t.Fatalf("expected fallback result when summarizer fails")
	}
	if result.Processed[0].Status != types.SummaryStatusPartial {
		t.Fatalf("expected partial status for fallback, got %s", result.Processed[0].Status)
	}
	if result.Stats.FallbackUsed != 1 {
		t.Fatalf("expected fallback_used stat=1, got %d", result.Stats.FallbackUsed)
	}
}
