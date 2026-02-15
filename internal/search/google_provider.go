package search

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"webresearch-cli-go/internal/types"
)

const (
	googleSearchModel = "gemini-2.5-flash"
	googleSearchURL   = "https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s"
)

type googleSearchRequest struct {
	Contents []struct {
		Role  string `json:"role"`
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"contents"`
	Tools            []map[string]any `json:"tools"`
	GenerationConfig struct {
		Temperature     float64 `json:"temperature"`
		MaxOutputTokens int     `json:"maxOutputTokens"`
	} `json:"generationConfig"`
}

type googleSearchResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		GroundingMetadata struct {
			GroundingChunks []struct {
				Web struct {
					URI   string `json:"uri"`
					Title string `json:"title"`
				} `json:"web"`
			} `json:"groundingChunks"`
			GroundingSupports []struct {
				Segment struct {
					Text string `json:"text"`
				} `json:"segment"`
				GroundingChunkIndices []int `json:"groundingChunkIndices"`
			} `json:"groundingSupports"`
		} `json:"groundingMetadata"`
	} `json:"candidates"`
	ModelVersion string `json:"modelVersion"`
	Error        *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error,omitempty"`
}

// searchGoogleSynthesized calls the Gemini API with Google Search grounding
// and returns a synthesized result with answer and grounded sources.
func (c *Client) searchGoogleSynthesized(query string, count int, apiKey string) (Result, error) {
	if strings.TrimSpace(apiKey) == "" {
		return Result{}, fmt.Errorf("google api key cannot be empty")
	}

	body := googleSearchRequest{}
	body.Contents = []struct {
		Role  string `json:"role"`
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	}{
		{
			Role: "user",
			Parts: []struct {
				Text string `json:"text"`
			}{
				{Text: query},
			},
		},
	}
	body.Tools = []map[string]any{{"google_search": map[string]any{}}}
	body.GenerationConfig.Temperature = 0
	body.GenerationConfig.MaxOutputTokens = 2048

	encoded, err := json.Marshal(body)
	if err != nil {
		return Result{}, fmt.Errorf("failed to marshal google search request: %w", err)
	}

	endpoint := fmt.Sprintf(googleSearchURL, url.PathEscape(googleSearchModel), url.QueryEscape(apiKey))
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return Result{}, fmt.Errorf("failed to create google search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := doWithRetry(c.httpClientFor(ProviderGoogle), req, 3)
	if err != nil {
		return Result{}, fmt.Errorf("google search request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return Result{}, fmt.Errorf("failed to read google search response: %w", err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		var parsedErr googleSearchResponse
		if json.Unmarshal(respBody, &parsedErr) == nil && parsedErr.Error != nil {
			status := strings.TrimSpace(parsedErr.Error.Status)
			if status != "" {
				return Result{}, fmt.Errorf("google search failed (%d %s): %s", resp.StatusCode, status, parsedErr.Error.Message)
			}
			codeStr := strconv.Itoa(parsedErr.Error.Code)
			return Result{}, fmt.Errorf("google search failed (%d %s): %s", resp.StatusCode, codeStr, parsedErr.Error.Message)
		}
		return Result{}, fmt.Errorf("google search failed (%d): %s", resp.StatusCode, truncate(string(respBody), 300))
	}

	var parsed googleSearchResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return Result{}, fmt.Errorf("failed to parse google search response: %w", err)
	}

	if len(parsed.Candidates) == 0 {
		return Result{}, fmt.Errorf("google search returned no candidates")
	}

	candidate := parsed.Candidates[0]
	grounding := candidate.GroundingMetadata

	// Extract synthesized answer text from content parts.
	var answerParts []string
	for _, part := range candidate.Content.Parts {
		if strings.TrimSpace(part.Text) != "" {
			answerParts = append(answerParts, part.Text)
		}
	}
	answer := strings.TrimSpace(strings.Join(answerParts, "\n\n"))

	// Map grounding supports (snippets) to URLs.
	snippetsByURL := map[string]string{}
	for _, support := range grounding.GroundingSupports {
		snippet := strings.TrimSpace(support.Segment.Text)
		if snippet == "" {
			continue
		}
		for _, idx := range support.GroundingChunkIndices {
			if idx < 0 || idx >= len(grounding.GroundingChunks) {
				continue
			}
			u := strings.TrimSpace(grounding.GroundingChunks[idx].Web.URI)
			if u == "" {
				continue
			}
			if _, exists := snippetsByURL[u]; !exists {
				snippetsByURL[u] = snippet
			}
		}
	}

	// Extract deduplicated sources from grounding chunks.
	var sources []types.SearchSource
	seen := map[string]struct{}{}
	for _, chunk := range grounding.GroundingChunks {
		u := strings.TrimSpace(chunk.Web.URI)
		if u == "" {
			continue
		}
		if _, exists := seen[u]; exists {
			continue
		}
		seen[u] = struct{}{}

		title := strings.TrimSpace(chunk.Web.Title)
		if title == "" {
			title = "Untitled"
		}
		sources = append(sources, types.SearchSource{
			Title:   title,
			URL:     u,
			Snippet: snippetsByURL[u],
		})
		if count > 0 && len(sources) >= count {
			break
		}
	}

	if answer == "" && len(sources) == 0 {
		return Result{}, fmt.Errorf("google search returned no results")
	}

	model := parsed.ModelVersion
	if model == "" {
		model = googleSearchModel
	}

	return Result{
		Provider: ProviderGoogle,
		Synthesized: &types.SynthesizedResult{
			Provider: string(ProviderGoogle),
			Answer:   answer,
			Sources:  sources,
			Model:    model,
		},
	}, nil
}
