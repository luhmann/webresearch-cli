package fetch

import (
	"html"
	"net/http"
	"regexp"
	"strings"
)

var (
	htmlTagRE        = regexp.MustCompile(`<[^>]*>`)
	htmlBlockBreakRE = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</div>|</li>|</tr>`)
	htmlListItemRE   = regexp.MustCompile(`(?i)<li[^>]*>`)
	htmlExcessNLRE   = regexp.MustCompile(`\n{3,}`)
)

// stripHTML removes HTML tags and decodes entities, converting block elements
// to newlines for readability.
func stripHTML(s string) string {
	// Replace block-level elements with newlines before stripping tags.
	s = strings.ReplaceAll(s, "<p>", "\n\n")
	s = htmlBlockBreakRE.ReplaceAllString(s, "\n")
	s = htmlListItemRE.ReplaceAllString(s, "- ")

	// Strip remaining tags.
	s = htmlTagRE.ReplaceAllString(s, "")

	// Decode HTML entities after tag stripping (so entities in attributes don't leak).
	s = html.UnescapeString(s)

	// Collapse excessive blank lines.
	s = htmlExcessNLRE.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// ScrapeResult holds extracted content and metadata about the extraction method.
type ScrapeResult struct {
	Content string // clean markdown text
	Method  string // e.g. "github-api", "wikipedia-api"
}

// Scraper attempts to extract content from a URL.
//
// Returns (result, nil) on success.
// Returns (nil, nil) if the URL doesn't match this scraper's domain — the
// caller should try the next scraper in the chain.
// Returns (nil, err) if the URL matched but extraction failed.
type Scraper interface {
	Scrape(url string, httpClient *http.Client) (*ScrapeResult, error)
}

// defaultScrapers returns the ordered chain of site-specific scrapers.
// Order matters: first match wins.
func defaultScrapers() []Scraper {
	return []Scraper{
		&githubScraper{},
		&wikipediaScraper{},
		&stackOverflowScraper{},
		&redditScraper{},
		&hackerNewsScraper{},
		&youtubeScraper{},
	}
}
