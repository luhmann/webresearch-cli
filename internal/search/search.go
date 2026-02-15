package search

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"webresearch-cli-go/internal/types"
)

const braveSearchURL = "https://api.search.brave.com/res/v1/web/search"

var ErrRateLimited = errors.New("brave rate limit hit after retries")

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 20 * time.Second},
	}
}

type braveResponse struct {
	Web struct {
		Results []struct {
			Title       string `json:"title"`
			URL         string `json:"url"`
			Description string `json:"description"`
		} `json:"results"`
	} `json:"web"`
}

func (c *Client) Search(query string, count int, apiKey string) ([]types.SearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("query cannot be empty")
	}
	if count <= 0 {
		return nil, fmt.Errorf("count must be greater than 0")
	}
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("brave api key cannot be empty")
	}

	endpoint, err := url.Parse(braveSearchURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse brave search URL: %w", err)
	}

	params := endpoint.Query()
	params.Set("q", query)
	params.Set("count", fmt.Sprintf("%d", count))
	endpoint.RawQuery = params.Encode()

	backoff := time.Second
	for attempt := 1; attempt <= 3; attempt++ {
		results, shouldRetry, err := c.performSearch(endpoint.String(), apiKey)
		if shouldRetry {
			if attempt == 3 {
				if err != nil {
					return nil, err
				}
				return nil, ErrRateLimited
			}
			time.Sleep(backoff)
			backoff *= 2
			continue
		}
		if err != nil {
			return nil, err
		}
		return results, nil
	}

	return nil, fmt.Errorf("search failed unexpectedly")
}

func (c *Client) performSearch(endpoint string, apiKey string) ([]types.SearchResult, bool, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("brave request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return nil, false, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, true, nil
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, false, fmt.Errorf(
			"brave search failed (%d): %s",
			resp.StatusCode,
			truncate(string(body), 300),
		)
	}

	var parsed braveResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, false, fmt.Errorf("failed to parse brave response: %w", err)
	}

	results := make([]types.SearchResult, 0, len(parsed.Web.Results))
	for _, item := range parsed.Web.Results {
		u := strings.TrimSpace(item.URL)
		if u == "" {
			continue
		}
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = "Untitled"
		}
		results = append(results, types.SearchResult{
			Title:       title,
			URL:         u,
			Description: strings.TrimSpace(item.Description),
		})
	}

	return results, false, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
