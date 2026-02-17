package fetch

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// wikipediaScraper extracts article content via the MediaWiki API.
type wikipediaScraper struct{}

// mediaWikiResponse represents the relevant parts of the MediaWiki API response.
type mediaWikiResponse struct {
	Query struct {
		Pages map[string]struct {
			Title   string `json:"title"`
			Missing bool   `json:"missing"`
			Extract string `json:"extract"`
		} `json:"pages"`
	} `json:"query"`
}

func (s *wikipediaScraper) Scrape(rawURL string, httpClient *http.Client) (*ScrapeResult, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil
	}

	// Match any *.wikipedia.org/wiki/ URL.
	if !strings.HasSuffix(parsed.Hostname(), ".wikipedia.org") {
		return nil, nil
	}
	if !strings.HasPrefix(parsed.Path, "/wiki/") {
		return nil, nil
	}

	// Extract language subdomain and article title.
	lang := strings.TrimSuffix(parsed.Hostname(), ".wikipedia.org")
	title := strings.TrimPrefix(parsed.Path, "/wiki/")
	if title == "" {
		return nil, fmt.Errorf("wikipedia: empty article title in URL %s", rawURL)
	}

	// Build the MediaWiki API URL.
	apiURL := fmt.Sprintf(
		"https://%s.wikipedia.org/w/api.php?action=query&titles=%s&prop=extracts&explaintext=1&redirects=1&format=json",
		lang,
		url.QueryEscape(title),
	)

	resp, err := httpClient.Get(apiURL)
	if err != nil {
		return nil, fmt.Errorf("wikipedia: API request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wikipedia: API returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("wikipedia: failed to read response: %w", err)
	}

	var mwResp mediaWikiResponse
	if err := json.Unmarshal(body, &mwResp); err != nil {
		return nil, fmt.Errorf("wikipedia: failed to parse JSON: %w", err)
	}

	// The pages map is keyed by page ID. A missing page has ID "-1".
	for id, page := range mwResp.Query.Pages {
		if id == "-1" || page.Missing {
			return nil, fmt.Errorf("wikipedia: article %q not found", title)
		}

		displayTitle := page.Title
		if displayTitle == "" {
			displayTitle = strings.ReplaceAll(title, "_", " ")
		}

		content := fmt.Sprintf("# %s\n\nSource: Wikipedia (%s)\n\n%s", displayTitle, lang, page.Extract)

		return &ScrapeResult{
			Content: content,
			Method:  "wikipedia-api",
		}, nil
	}

	return nil, fmt.Errorf("wikipedia: no pages in API response for %q", title)
}
