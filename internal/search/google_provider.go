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
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error,omitempty"`
}

func (c *Client) searchGoogle(query string, count int, apiKey string) ([]types.SearchResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("google api key cannot be empty")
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
	body.GenerationConfig.MaxOutputTokens = 512

	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal google search request: %w", err)
	}

	endpoint := fmt.Sprintf(googleSearchURL, url.PathEscape(googleSearchModel), url.QueryEscape(apiKey))
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("failed to create google search request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google search request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return nil, fmt.Errorf("failed to read google search response: %w", err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		var parsedErr googleSearchResponse
		if json.Unmarshal(respBody, &parsedErr) == nil && parsedErr.Error != nil {
			status := strings.TrimSpace(parsedErr.Error.Status)
			if status != "" {
				return nil, fmt.Errorf(
					"google search failed (%d %s): %s",
					resp.StatusCode,
					status,
					parsedErr.Error.Message,
				)
			}
			codeStr := strconv.Itoa(parsedErr.Error.Code)
			return nil, fmt.Errorf("google search failed (%d %s): %s", resp.StatusCode, codeStr, parsedErr.Error.Message)
		}
		return nil, fmt.Errorf("google search failed (%d): %s", resp.StatusCode, truncate(string(respBody), 300))
	}

	var parsed googleSearchResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse google search response: %w", err)
	}

	if len(parsed.Candidates) == 0 {
		return nil, nil
	}

	grounding := parsed.Candidates[0].GroundingMetadata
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

	results := make([]types.SearchResult, 0, len(grounding.GroundingChunks))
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
		results = append(results, types.SearchResult{
			Title:       title,
			URL:         u,
			Description: snippetsByURL[u],
		})
		if count > 0 && len(results) >= count {
			break
		}
	}

	return results, nil
}
