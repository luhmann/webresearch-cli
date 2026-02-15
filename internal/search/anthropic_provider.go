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

const (
	anthropicSearchURL   = "https://api.anthropic.com/v1/messages"
	anthropicSearchModel = "claude-haiku-4-5-20251001"
)

type anthropicSearchRequest struct {
	Model     string `json:"model"`
	MaxTokens int    `json:"max_tokens"`
	Tools     []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"tools"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

type anthropicSearchResponse struct {
	Content []struct {
		Type      string `json:"type"`
		Citations []struct {
			URL       string `json:"url"`
			Title     string `json:"title"`
			CitedText string `json:"cited_text"`
		} `json:"citations"`
		Content []struct {
			Type  string `json:"type"`
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"content"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) searchAnthropic(query string, count int, apiKey string) ([]types.SearchResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("anthropic api key cannot be empty")
	}

	body := anthropicSearchRequest{
		Model:     anthropicSearchModel,
		MaxTokens: 1024,
		Tools: []struct {
			Type string `json:"type"`
			Name string `json:"name"`
		}{
			{Type: "web_search_20250305", Name: "web_search"},
		},
		Messages: []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}{
			{Role: "user", Content: query},
		},
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal anthropic search request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, anthropicSearchURL, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("failed to create anthropic search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("anthropic-beta", "web-search-2025-03-05")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("anthropic search request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return nil, fmt.Errorf("failed to read anthropic search response: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		var parsedErr anthropicSearchResponse
		if json.Unmarshal(respBody, &parsedErr) == nil && parsedErr.Error != nil && strings.TrimSpace(parsedErr.Error.Message) != "" {
			return nil, fmt.Errorf("anthropic search failed (%d): %s", resp.StatusCode, parsedErr.Error.Message)
		}
		return nil, fmt.Errorf("anthropic search failed (%d): %s", resp.StatusCode, truncate(string(respBody), 300))
	}

	var parsed anthropicSearchResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse anthropic search response: %w", err)
	}

	seen := map[string]struct{}{}
	results := make([]types.SearchResult, 0, count)

	appendResult := func(title string, u string, description string) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		if _, exists := seen[u]; exists {
			return
		}
		seen[u] = struct{}{}
		title = strings.TrimSpace(title)
		if title == "" {
			title = "Untitled"
		}
		results = append(results, types.SearchResult{
			Title:       title,
			URL:         u,
			Description: strings.TrimSpace(description),
		})
	}

	for _, block := range parsed.Content {
		if block.Type == "web_search_tool_result" {
			for _, item := range block.Content {
				if item.Type != "web_search_result" {
					continue
				}
				appendResult(item.Title, item.URL, "")
			}
		}
		if block.Type == "text" {
			for _, citation := range block.Citations {
				appendResult(citation.Title, citation.URL, citation.CitedText)
			}
		}
	}

	if count > 0 && len(results) > count {
		results = results[:count]
	}
	return results, nil
}
