package search

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"webresearch-cli-go/internal/types"
)

const exaSearchURL = "https://api.exa.ai/search"

type exaSearchRequest struct {
	Query      string `json:"query"`
	NumResults int    `json:"numResults"`
	Type       string `json:"type"`
}

type exaSearchResponse struct {
	Results []struct {
		Title      string   `json:"title"`
		URL        string   `json:"url"`
		Text       string   `json:"text"`
		Highlights []string `json:"highlights"`
	} `json:"results"`
}

func (c *Client) searchExa(query string, count int, apiKey string) ([]types.SearchResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("exa api key cannot be empty")
	}

	payload := exaSearchRequest{
		Query:      query,
		NumResults: count,
		Type:       "auto",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal exa request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, exaSearchURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to create exa request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)

	resp, err := doWithRetry(c.httpClientFor(ProviderExa), req, 3)
	if err != nil {
		return nil, fmt.Errorf("exa request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return nil, fmt.Errorf("failed to read exa response: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("exa search failed (%d): %s", resp.StatusCode, truncate(string(respBody), 300))
	}

	var parsed exaSearchResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse exa response: %w", err)
	}

	results := make([]types.SearchResult, 0, len(parsed.Results))
	for _, item := range parsed.Results {
		u := strings.TrimSpace(item.URL)
		if u == "" {
			continue
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = "Untitled"
		}
		description := strings.TrimSpace(item.Text)
		if description == "" && len(item.Highlights) > 0 {
			description = strings.TrimSpace(strings.Join(item.Highlights, " "))
		}
		results = append(results, types.SearchResult{
			Title:       title,
			URL:         u,
			Description: description,
		})
	}

	return results, nil
}
