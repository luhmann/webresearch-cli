package fetch

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 1. URL Matching Tests
// ---------------------------------------------------------------------------

func TestGitHubScraper_URLMatching(t *testing.T) {
	// We need an httptest server because matched URLs will attempt API calls.
	// For non-matching URLs the server is never contacted.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	s := &githubScraper{}
	client := srv.Client()

	tests := []struct {
		name    string
		url     string
		wantNil bool // expect (nil, nil) — URL doesn't match
	}{
		{"repo root", "https://github.com/owner/repo", false},
		{"issue URL", "https://github.com/owner/repo/issues/123", false},
		{"pull URL", "https://github.com/owner/repo/pull/456", false},
		{"gitlab", "https://gitlab.com/owner/repo", true},
		{"github root no repo", "https://github.com/owner", true},
		{"github.com bare", "https://github.com", true},
		{"tree path", "https://github.com/owner/repo/tree/main/src", true},
		{"blob path", "https://github.com/owner/repo/blob/main/file.go", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Scrape(tc.url, client)
			if tc.wantNil {
				if result != nil || err != nil {
					t.Errorf("expected (nil, nil) for %q, got result=%v err=%v", tc.url, result, err)
				}
			} else {
				// Matched URLs will fail because the test server doesn't serve the GitHub API,
				// but result should not be (nil, nil) — we expect an error or a result.
				if result == nil && err == nil {
					t.Errorf("expected URL %q to match githubScraper, got (nil, nil)", tc.url)
				}
			}
		})
	}
}

func TestWikipediaScraper_URLMatching(t *testing.T) {
	s := &wikipediaScraper{}
	client := &http.Client{Timeout: 2 * time.Second}

	tests := []struct {
		name    string
		url     string
		wantNil bool
	}{
		{"en wiki article", "https://en.wikipedia.org/wiki/Go_(programming_language)", false},
		{"de wiki article", "https://de.wikipedia.org/wiki/Berlin", false},
		{"index.php URL", "https://en.wikipedia.org/w/index.php?title=Go", true},
		{"non-wikipedia", "https://example.com/wiki/Test", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Scrape(tc.url, client)
			if tc.wantNil {
				if result != nil || err != nil {
					t.Errorf("expected (nil, nil) for %q, got result=%v err=%v", tc.url, result, err)
				}
			} else {
				// Matched URLs will fail because they hit the real API, but should not be (nil, nil).
				if result == nil && err == nil {
					t.Errorf("expected URL %q to match wikipediaScraper, got (nil, nil)", tc.url)
				}
			}
		})
	}
}

func TestStackOverflowScraper_URLMatching(t *testing.T) {
	s := &stackOverflowScraper{}
	client := &http.Client{Timeout: 2 * time.Second}

	tests := []struct {
		name    string
		url     string
		wantNil bool
	}{
		{"question ID only", "https://stackoverflow.com/questions/12345", false},
		{"question with slug", "https://stackoverflow.com/questions/12345/some-slug", false},
		{"users page", "https://stackoverflow.com/users/123", true},
		{"askubuntu", "https://askubuntu.com/questions/123", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Scrape(tc.url, client)
			if tc.wantNil {
				if result != nil || err != nil {
					t.Errorf("expected (nil, nil) for %q, got result=%v err=%v", tc.url, result, err)
				}
			} else {
				if result == nil && err == nil {
					t.Errorf("expected URL %q to match stackOverflowScraper, got (nil, nil)", tc.url)
				}
			}
		})
	}
}

func TestRedditScraper_URLMatching(t *testing.T) {
	s := &redditScraper{}
	client := &http.Client{Timeout: 2 * time.Second}

	tests := []struct {
		name    string
		url     string
		wantNil bool
	}{
		{"www post", "https://www.reddit.com/r/golang/comments/abc123/title", false},
		{"old reddit post", "https://old.reddit.com/r/test/comments/xyz/some_title", false},
		{"subreddit no comments", "https://reddit.com/r/golang", true},
		{"twitter", "https://twitter.com/user/status/123", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Scrape(tc.url, client)
			if tc.wantNil {
				if result != nil || err != nil {
					t.Errorf("expected (nil, nil) for %q, got result=%v err=%v", tc.url, result, err)
				}
			} else {
				if result == nil && err == nil {
					t.Errorf("expected URL %q to match redditScraper, got (nil, nil)", tc.url)
				}
			}
		})
	}
}

func TestHackerNewsScraper_URLMatching(t *testing.T) {
	s := &hackerNewsScraper{}
	client := &http.Client{Timeout: 2 * time.Second}

	tests := []struct {
		name    string
		url     string
		wantNil bool
	}{
		{"item with id", "https://news.ycombinator.com/item?id=12345", false},
		{"front page", "https://news.ycombinator.com/", true},
		{"embedded in other host", "https://example.com/news.ycombinator.com/item?id=123", true},
		{"no id param", "https://news.ycombinator.com/item", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Scrape(tc.url, client)
			if tc.wantNil {
				if result != nil || err != nil {
					t.Errorf("expected (nil, nil) for %q, got result=%v err=%v", tc.url, result, err)
				}
			} else {
				if result == nil && err == nil {
					t.Errorf("expected URL %q to match hackerNewsScraper, got (nil, nil)", tc.url)
				}
			}
		})
	}
}

func TestYouTubeScraper_URLMatching(t *testing.T) {
	s := &youtubeScraper{}
	client := &http.Client{Timeout: 2 * time.Second}

	tests := []struct {
		name    string
		url     string
		wantNil bool
	}{
		{"watch URL", "https://youtube.com/watch?v=dQw4w9WgXcJ", false},
		{"short URL", "https://youtu.be/dQw4w9WgXcJ", false},
		{"shorts URL", "https://youtube.com/shorts/dQw4w9WgXcJ", false},
		{"playlist", "https://youtube.com/playlist?list=PLtest12345", true},
		{"invalid video ID", "https://youtube.com/watch?v=invalid!", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := s.Scrape(tc.url, client)
			if tc.wantNil {
				if result != nil || err != nil {
					t.Errorf("expected (nil, nil) for %q, got result=%v err=%v", tc.url, result, err)
				}
			} else {
				if result == nil && err == nil {
					t.Errorf("expected URL %q to match youtubeScraper, got (nil, nil)", tc.url)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 2. Mock API Response Tests
// ---------------------------------------------------------------------------

func TestWikipediaScraper_MockAPI(t *testing.T) {
	mwResponse := map[string]interface{}{
		"query": map[string]interface{}{
			"pages": map[string]interface{}{
				"12345": map[string]interface{}{
					"title":   "Go (programming language)",
					"extract": "Go is a statically typed, compiled high-level programming language designed at Google.",
				},
			},
		},
	}
	respBytes, _ := json.Marshal(mwResponse)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(respBytes)
	}))
	defer srv.Close()

	// The wikipedia scraper constructs its own API URL based on the host in the
	// input URL. We cannot override that easily. Instead, we test the formatting
	// by pointing the httpClient's transport at our test server.
	transport := &rewriteTransport{
		base:    http.DefaultTransport,
		rewrite: srv.URL,
	}
	client := &http.Client{Transport: transport}

	s := &wikipediaScraper{}
	result, err := s.Scrape("https://en.wikipedia.org/wiki/Go_(programming_language)", client)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if !strings.HasPrefix(result.Content, "# Go (programming language)") {
		t.Errorf("expected content to start with title header, got: %s", firstLine(result.Content))
	}
	if !strings.Contains(result.Content, "Source: Wikipedia (en)") {
		t.Error("expected content to contain 'Source: Wikipedia (en)'")
	}
	if !strings.Contains(result.Content, "Go is a statically typed") {
		t.Error("expected content to contain the extract text")
	}
	if result.Method != "wikipedia-api" {
		t.Errorf("expected method 'wikipedia-api', got %q", result.Method)
	}
}

func TestGitHubScraper_MockRepoAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/owner/repo":
			json.NewEncoder(w).Encode(ghRepo{
				FullName:    "owner/repo",
				Description: "A test repo",
				Language:    "Go",
				Stars:       100,
				Forks:       10,
				OpenIssues:  5,
				License:     &ghLicense{Name: "MIT"},
				PushedAt:    "2024-01-01T00:00:00Z",
			})
		case "/repos/owner/repo/readme":
			json.NewEncoder(w).Encode(ghReadme{
				Content:  "IyBUZXN0IFJFQURNRQoKVGhpcyBpcyBhIHRlc3Qu", // base64 of "# Test README\n\nThis is a test."
				Encoding: "base64",
			})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	transport := &rewriteTransport{
		base:    http.DefaultTransport,
		rewrite: srv.URL,
	}
	client := &http.Client{Transport: transport}

	s := &githubScraper{}
	result, err := s.Scrape("https://github.com/owner/repo", client)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if !strings.Contains(result.Content, "# owner/repo") {
		t.Error("expected content to contain repo title")
	}
	if !strings.Contains(result.Content, "**Language:** Go") {
		t.Error("expected content to contain language")
	}
	if !strings.Contains(result.Content, "**Stars:** 100") {
		t.Error("expected content to contain star count")
	}
	if !strings.Contains(result.Content, "**License:** MIT") {
		t.Error("expected content to contain license")
	}
	if !strings.Contains(result.Content, "## README") {
		t.Error("expected content to contain README section")
	}
	if !strings.Contains(result.Content, "This is a test.") {
		t.Error("expected content to contain decoded README text")
	}
	if result.Method != "github-api" {
		t.Errorf("expected method 'github-api', got %q", result.Method)
	}
}

func TestGitHubScraper_MockIssueAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/repos/owner/repo/issues/1" && r.URL.RawQuery == "":
			json.NewEncoder(w).Encode(ghIssue{
				Title:     "Bug report",
				Number:    1,
				State:     "open",
				User:      ghUser{Login: "testuser"},
				CreatedAt: "2024-01-01T00:00:00Z",
				Comments:  1,
				Labels:    []ghLabel{{Name: "bug"}},
				Body:      "Something is broken",
			})
		case r.URL.Path == "/repos/owner/repo/issues/1/comments":
			json.NewEncoder(w).Encode([]ghComment{
				{
					User:      ghUser{Login: "responder"},
					CreatedAt: "2024-01-02T00:00:00Z",
					Body:      "Fixed in v2",
				},
			})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	transport := &rewriteTransport{
		base:    http.DefaultTransport,
		rewrite: srv.URL,
	}
	client := &http.Client{Transport: transport}

	s := &githubScraper{}
	result, err := s.Scrape("https://github.com/owner/repo/issues/1", client)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	if !strings.Contains(result.Content, "# Bug report (#1)") {
		t.Error("expected content to contain issue title")
	}
	if !strings.Contains(result.Content, "**State:** open") {
		t.Error("expected content to contain state")
	}
	if !strings.Contains(result.Content, "**Author:** testuser") {
		t.Error("expected content to contain author")
	}
	if !strings.Contains(result.Content, "bug") {
		t.Error("expected content to contain label")
	}
	if !strings.Contains(result.Content, "Something is broken") {
		t.Error("expected content to contain issue body")
	}
	if !strings.Contains(result.Content, "## Comments") {
		t.Error("expected content to contain comments section")
	}
	if !strings.Contains(result.Content, "responder") {
		t.Error("expected content to contain commenter name")
	}
	if !strings.Contains(result.Content, "Fixed in v2") {
		t.Error("expected content to contain comment body")
	}
	if result.Method != "github-api" {
		t.Errorf("expected method 'github-api', got %q", result.Method)
	}
}

// ---------------------------------------------------------------------------
// 3. stripHTML Tests
// ---------------------------------------------------------------------------

func TestStripHTML(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		contains []string
		exact    string // if non-empty, check exact match after TrimSpace
	}{
		{
			name:  "basic tags",
			input: "<p>Hello</p>",
			exact: "Hello",
		},
		{
			name:  "entities",
			input: "&amp; &lt; &gt; &quot;",
			exact: `& < > "`,
		},
		{
			name:     "list items",
			input:    "<ul><li>one</li><li>two</li></ul>",
			contains: []string{"- one", "- two"},
		},
		{
			name:  "nested tags",
			input: "<div><p>text</p></div>",
			exact: "text",
		},
		{
			name:  "empty input",
			input: "",
			exact: "",
		},
		{
			name:  "br tags",
			input: "line1<br>line2<br/>line3",
			exact: "line1\nline2\nline3",
		},
		{
			name:     "mixed content",
			input:    "<h1>Title</h1><p>Paragraph with <strong>bold</strong> text.</p>",
			contains: []string{"Title", "Paragraph with bold text."},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := stripHTML(tc.input)
			if tc.exact != "" || tc.input == "" {
				if strings.TrimSpace(got) != tc.exact {
					t.Errorf("stripHTML(%q) = %q, want %q", tc.input, strings.TrimSpace(got), tc.exact)
				}
			}
			for _, want := range tc.contains {
				if !strings.Contains(got, want) {
					t.Errorf("stripHTML(%q) = %q, expected to contain %q", tc.input, got, want)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 4. YouTube extractVideoID Tests
// ---------------------------------------------------------------------------

func TestExtractVideoID(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{"standard watch", "https://www.youtube.com/watch?v=dQw4w9WgXcJ", "dQw4w9WgXcJ"},
		{"short URL", "https://youtu.be/dQw4w9WgXcJ", "dQw4w9WgXcJ"},
		{"shorts URL", "https://www.youtube.com/shorts/dQw4w9WgXcJ", "dQw4w9WgXcJ"},
		{"mobile URL", "https://m.youtube.com/watch?v=dQw4w9WgXcJ", "dQw4w9WgXcJ"},
		{"no www", "https://youtube.com/watch?v=dQw4w9WgXcJ", "dQw4w9WgXcJ"},
		{"invalid chars", "https://www.youtube.com/watch?v=invalid!", ""},
		{"too short ID", "https://www.youtube.com/watch?v=abc", ""},
		{"playlist URL", "https://www.youtube.com/playlist?list=PLtest", ""},
		{"wrong host", "https://example.com/watch?v=dQw4w9WgXcJ", ""},
		{"empty string", "", ""},
		{"watch with extra params", "https://www.youtube.com/watch?v=dQw4w9WgXcJ&t=60", "dQw4w9WgXcJ"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := extractVideoID(tc.url)
			if got != tc.want {
				t.Errorf("extractVideoID(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 5. VTT Parsing Tests
// ---------------------------------------------------------------------------

func TestParseVTT(t *testing.T) {
	t.Run("basic transcript with dedup", func(t *testing.T) {
		input := `WEBVTT
Kind: captions
Language: en

00:00:01.000 --> 00:00:05.000
Hello world

00:00:05.000 --> 00:00:10.000
Hello world

00:00:10.000 --> 00:00:15.000
This is a test`

		got := parseVTT(input)
		want := "Hello world\nThis is a test"
		if got != want {
			t.Errorf("parseVTT() = %q, want %q", got, want)
		}
	})

	t.Run("empty input", func(t *testing.T) {
		got := parseVTT("")
		if got != "" {
			t.Errorf("parseVTT('') = %q, want empty", got)
		}
	})

	t.Run("strips VTT tags", func(t *testing.T) {
		input := `WEBVTT

00:00:01.000 --> 00:00:05.000
<c>Hello</c> <00:00:02.000>world`

		got := parseVTT(input)
		if !strings.Contains(got, "Hello") {
			t.Error("expected output to contain 'Hello'")
		}
		if !strings.Contains(got, "world") {
			t.Error("expected output to contain 'world'")
		}
		if strings.Contains(got, "<c>") || strings.Contains(got, "<00:00") {
			t.Error("expected VTT tags to be stripped")
		}
	})

	t.Run("skips numeric cue IDs", func(t *testing.T) {
		input := `WEBVTT

1
00:00:01.000 --> 00:00:05.000
First line

2
00:00:05.000 --> 00:00:10.000
Second line`

		got := parseVTT(input)
		want := "First line\nSecond line"
		if got != want {
			t.Errorf("parseVTT() = %q, want %q", got, want)
		}
	})

	t.Run("header only", func(t *testing.T) {
		input := `WEBVTT
Kind: captions
Language: en`

		got := parseVTT(input)
		if got != "" {
			t.Errorf("parseVTT(header only) = %q, want empty", got)
		}
	})
}

// ---------------------------------------------------------------------------
// 6. Scraper Chain Integration Test
// ---------------------------------------------------------------------------

func TestDefaultScrapers_Order(t *testing.T) {
	scrapers := defaultScrapers()

	expectedTypes := []string{
		"*fetch.githubScraper",
		"*fetch.wikipediaScraper",
		"*fetch.stackOverflowScraper",
		"*fetch.redditScraper",
		"*fetch.hackerNewsScraper",
		"*fetch.youtubeScraper",
	}

	if len(scrapers) != len(expectedTypes) {
		t.Fatalf("expected %d scrapers, got %d", len(expectedTypes), len(scrapers))
	}

	for i, s := range scrapers {
		got := fmt.Sprintf("%T", s)
		if got != expectedTypes[i] {
			t.Errorf("scraper[%d]: expected type %s, got %s", i, expectedTypes[i], got)
		}
	}
}

func TestScraperChain_NonMatchingURL(t *testing.T) {
	// A URL that matches no scraper should get (nil, nil) from all of them.
	scrapers := defaultScrapers()
	client := &http.Client{Timeout: 2 * time.Second}
	url := "https://example.com/some-random-page"

	for _, s := range scrapers {
		result, err := s.Scrape(url, client)
		if result != nil || err != nil {
			t.Errorf("scraper %T should return (nil, nil) for %q, got result=%v err=%v",
				s, url, result, err)
		}
	}
}

func TestScraperChain_GitHubMatchesFirst(t *testing.T) {
	// Verify that for a GitHub URL, only the githubScraper claims it.
	scrapers := defaultScrapers()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()
	client := srv.Client()

	githubURL := "https://github.com/owner/repo"

	// The first scraper (github) should match (returning non-nil result or error).
	result, err := scrapers[0].Scrape(githubURL, client)
	if result == nil && err == nil {
		t.Error("expected githubScraper to match the GitHub URL")
	}

	// All other scrapers should return (nil, nil).
	for i := 1; i < len(scrapers); i++ {
		result, err = scrapers[i].Scrape(githubURL, client)
		if result != nil || err != nil {
			t.Errorf("scraper[%d] (%T) should not match GitHub URL, got result=%v err=%v",
				i, scrapers[i], result, err)
		}
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// rewriteTransport rewrites all request URLs to point at a test server
// while preserving the original path and query string. This allows scrapers
// that hardcode external API hostnames (e.g. api.github.com) to be tested
// against an httptest.NewServer.
type rewriteTransport struct {
	base    http.RoundTripper
	rewrite string // test server base URL, e.g. "http://127.0.0.1:12345"
}

func (t *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Rewrite scheme + host to point at the test server.
	newURL := t.rewrite + req.URL.Path
	if req.URL.RawQuery != "" {
		newURL += "?" + req.URL.RawQuery
	}
	newReq, err := http.NewRequestWithContext(req.Context(), req.Method, newURL, req.Body)
	if err != nil {
		return nil, err
	}
	newReq.Header = req.Header
	return t.base.RoundTrip(newReq)
}

// firstLine returns the first line of s for use in error messages.
func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return s[:idx]
	}
	return s
}
