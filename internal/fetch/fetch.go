package fetch

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	trafilatura "github.com/markusmobius/go-trafilatura"
)

const (
	maxContentChars            = 50_000
	trafilaturaMinSuccessChars = 200
)

var multilineBreakRE = regexp.MustCompile(`\n{3,}`)

type Client struct {
	httpClient *http.Client
	scrapers   []Scraper
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 25 * time.Second},
		scrapers:   defaultScrapers(),
	}
}

func (c *Client) Fetch(urlStr string) (string, error) {
	if !isSafeFetchTarget(urlStr) {
		return "", fmt.Errorf("blocked unsafe URL target")
	}

	// Try site-specific scrapers first.
	var scraperContent string
	for _, s := range c.scrapers {
		result, err := s.Scrape(urlStr, c.httpClient)
		if err != nil {
			// URL matched but extraction failed — fall through to generic.
			break
		}
		if result != nil {
			if len(result.Content) >= trafilaturaMinSuccessChars {
				return truncate(result.Content, maxContentChars), nil
			}
			// Keep short scraper content as fallback.
			scraperContent = result.Content
			break
		}
	}

	// Generic path: trafilatura → Jina fallback.
	content, err := c.fetchViaTrafilatura(urlStr)
	if err == nil && content != "" && len(content) >= trafilaturaMinSuccessChars {
		return truncate(content, maxContentChars), nil
	}

	fallback, fallbackErr := c.fetchViaJina(urlStr)
	if fallbackErr == nil && strings.TrimSpace(fallback) != "" {
		return truncate(fallback, maxContentChars), nil
	}

	// If a scraper returned short but valid content, prefer it over nothing.
	if scraperContent != "" {
		return truncate(scraperContent, maxContentChars), nil
	}

	if err != nil {
		return "", err
	}
	if fallbackErr != nil {
		return "", fallbackErr
	}
	return "", fmt.Errorf("no extractable content")
}

func (c *Client) fetchViaTrafilatura(urlStr string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create page request: %w", err)
	}
	req.Header.Set("User-Agent", "webresearch-cli/0.1")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch page: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return "", fmt.Errorf("page fetch failed with status %d", resp.StatusCode)
	}

	htmlBody, err := io.ReadAll(io.LimitReader(resp.Body, 4_000_000))
	if err != nil {
		return "", fmt.Errorf("failed to read page body: %w", err)
	}

	parsedURL, _ := url.Parse(urlStr)
	result, err := trafilatura.Extract(bytes.NewReader(htmlBody), trafilatura.Options{
		OriginalURL:     parsedURL,
		EnableFallback:  true,
		ExcludeComments: true,
		IncludeLinks:    false,
		IncludeImages:   false,
		Deduplicate:     true,
	})
	if err != nil {
		return "", fmt.Errorf("trafilatura extraction failed: %w", err)
	}

	text := normalizeWhitespace(result.ContentText)
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("trafilatura returned empty content")
	}
	return text, nil
}

func (c *Client) fetchViaJina(urlStr string) (string, error) {
	jinaURL := "https://r.jina.ai/" + urlStr
	req, err := http.NewRequest(http.MethodGet, jinaURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create jina request: %w", err)
	}
	req.Header.Set("User-Agent", "webresearch-cli/0.1")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("jina request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return "", fmt.Errorf("jina returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4_000_000))
	if err != nil {
		return "", fmt.Errorf("failed to read jina body: %w", err)
	}

	text := normalizeWhitespace(string(body))
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("jina returned empty content")
	}
	return text, nil
}

func isSafeFetchTarget(urlStr string) bool {
	parsed, err := url.Parse(urlStr)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return false
	}
	if host == "localhost" {
		return false
	}

	ip := net.ParseIP(host)
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	return true
}

func normalizeWhitespace(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = multilineBreakRE.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func truncate(s string, maxChars int) string {
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return string(runes[:maxChars])
}
