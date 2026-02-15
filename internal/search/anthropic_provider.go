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

type anthropicMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicTool struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type anthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	Tools     []anthropicTool    `json:"tools"`
	Messages  []anthropicMessage `json:"messages"`
}

// Response types matching the three content block types returned by Anthropic web_search.
type anthropicWebSearchResult struct {
	Type    string `json:"type"` // "web_search_result"
	Title   string `json:"title"`
	URL     string `json:"url"`
	PageAge string `json:"page_age"`
}

type anthropicCitation struct {
	Type      string `json:"type"` // "web_search_result_location"
	URL       string `json:"url"`
	Title     string `json:"title"`
	CitedText string `json:"cited_text"`
}

type anthropicContentBlock struct {
	Type string `json:"type"`
	// text blocks
	Text      string              `json:"text,omitempty"`
	Citations []anthropicCitation `json:"citations,omitempty"`
	// server_tool_use blocks
	Name  string                 `json:"name,omitempty"`
	Input map[string]interface{} `json:"input,omitempty"`
	// web_search_tool_result blocks
	Content []anthropicWebSearchResult `json:"content,omitempty"`
}

type anthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type anthropicResponse struct {
	ID      string                  `json:"id"`
	Model   string                  `json:"model"`
	Content []anthropicContentBlock `json:"content"`
	Usage   anthropicUsage          `json:"usage"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// searchAnthropicSynthesized calls the Anthropic Messages API with web_search tool
// and returns a synthesized result with answer, sources, and citations.
func (c *Client) searchAnthropicSynthesized(query string, count int, apiKey string) (Result, error) {
	if strings.TrimSpace(apiKey) == "" {
		return Result{}, fmt.Errorf("anthropic api key cannot be empty")
	}

	body := anthropicRequest{
		Model:     anthropicSearchModel,
		MaxTokens: 4096,
		Tools:     []anthropicTool{{Type: "web_search_20250305", Name: "web_search"}},
		Messages:  []anthropicMessage{{Role: "user", Content: query}},
	}

	encoded, err := json.Marshal(body)
	if err != nil {
		return Result{}, fmt.Errorf("failed to marshal anthropic search request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, anthropicSearchURL, bytes.NewReader(encoded))
	if err != nil {
		return Result{}, fmt.Errorf("failed to create anthropic search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := doWithRetry(c.httpClientFor(ProviderAnthropic), req, 3)
	if err != nil {
		return Result{}, fmt.Errorf("anthropic search request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return Result{}, fmt.Errorf("failed to read anthropic search response: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		var parsedErr anthropicResponse
		if json.Unmarshal(respBody, &parsedErr) == nil && parsedErr.Error != nil && strings.TrimSpace(parsedErr.Error.Message) != "" {
			return Result{}, fmt.Errorf("anthropic search failed (%d): %s", resp.StatusCode, parsedErr.Error.Message)
		}
		return Result{}, fmt.Errorf("anthropic search failed (%d): %s", resp.StatusCode, truncate(string(respBody), 300))
	}

	var parsed anthropicResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return Result{}, fmt.Errorf("failed to parse anthropic search response: %w", err)
	}

	// Extract synthesized answer, sources, and citations from content blocks.
	var answerParts []string
	seen := map[string]struct{}{}
	var sources []types.SearchSource

	for _, block := range parsed.Content {
		switch block.Type {
		case "web_search_tool_result":
			for _, item := range block.Content {
				if item.Type != "web_search_result" {
					continue
				}
				u := strings.TrimSpace(item.URL)
				if u == "" {
					continue
				}
				if _, exists := seen[u]; exists {
					continue
				}
				seen[u] = struct{}{}
				title := strings.TrimSpace(item.Title)
				if title == "" {
					title = "Untitled"
				}
				sources = append(sources, types.SearchSource{Title: title, URL: u})
			}
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				answerParts = append(answerParts, block.Text)
			}
			for _, c := range block.Citations {
				u := strings.TrimSpace(c.URL)
				if u == "" {
					continue
				}
				if _, exists := seen[u]; !exists {
					seen[u] = struct{}{}
					title := strings.TrimSpace(c.Title)
					if title == "" {
						title = "Untitled"
					}
					sources = append(sources, types.SearchSource{Title: title, URL: u, CitedText: c.CitedText})
				}
			}
		}
	}

	answer := strings.TrimSpace(strings.Join(answerParts, "\n\n"))
	if answer == "" && len(sources) == 0 {
		return Result{}, fmt.Errorf("anthropic search returned no results")
	}

	if count > 0 && len(sources) > count {
		sources = sources[:count]
	}

	return Result{
		Provider: ProviderAnthropic,
		Synthesized: &types.SynthesizedResult{
			Provider: string(ProviderAnthropic),
			Answer:   answer,
			Sources:  sources,
			Model:    parsed.Model,
		},
	}, nil
}
