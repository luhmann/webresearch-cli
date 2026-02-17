package fetch

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// redditScraper extracts post and comment content via Reddit's .json endpoint.
type redditScraper struct{}

func (s *redditScraper) Scrape(rawURL string, httpClient *http.Client) (*ScrapeResult, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil
	}

	// Match reddit.com, www.reddit.com, old.reddit.com post URLs.
	host := parsed.Hostname()
	if host != "reddit.com" && host != "www.reddit.com" && host != "old.reddit.com" {
		return nil, nil
	}
	if !strings.Contains(parsed.Path, "/comments/") {
		return nil, nil
	}

	// Build the JSON endpoint URL by appending .json to the path.
	jsonURL := fmt.Sprintf("https://www.reddit.com%s.json", strings.TrimSuffix(parsed.Path, "/"))

	req, err := http.NewRequest("GET", jsonURL, nil)
	if err != nil {
		return nil, fmt.Errorf("reddit: failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", "webresearch-cli/0.1")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reddit: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reddit: returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4_000_000))
	if err != nil {
		return nil, fmt.Errorf("reddit: failed to read response: %w", err)
	}

	// Reddit returns an array of two listing objects.
	var listings []interface{}
	if err := json.Unmarshal(body, &listings); err != nil {
		return nil, fmt.Errorf("reddit: failed to parse JSON: %w", err)
	}
	if len(listings) < 2 {
		return nil, fmt.Errorf("reddit: unexpected response structure (got %d listings)", len(listings))
	}

	// Extract post data from the first listing.
	post, err := extractRedditPost(listings[0])
	if err != nil {
		return nil, fmt.Errorf("reddit: %w", err)
	}

	// Extract comments from the second listing.
	comments := extractRedditComments(listings[1])

	// Format output as markdown.
	var sb strings.Builder

	upvotePercent := int(post.upvoteRatio * 100)
	fmt.Fprintf(&sb, "# %s\n", post.title)
	fmt.Fprintf(&sb, "**r/%s** | **Score:** %d (%d%%) | **Comments:** %d | **Author:** u/%s\n",
		post.subreddit, post.score, upvotePercent, post.numComments, post.author)

	if post.selftext != "" {
		fmt.Fprintf(&sb, "\n%s\n", post.selftext)
	}

	if len(comments) > 0 {
		sb.WriteString("\n## Top Comments\n")
		for i, c := range comments {
			if i > 0 {
				sb.WriteString("\n---\n")
			}
			fmt.Fprintf(&sb, "\n### u/%s (score: %d)\n%s\n", c.author, c.score, c.body)
		}
	}

	return &ScrapeResult{
		Content: sb.String(),
		Method:  "reddit-json",
	}, nil
}

type redditPost struct {
	title       string
	selftext    string
	score       int
	upvoteRatio float64
	numComments int
	author      string
	subreddit   string
}

type redditComment struct {
	author string
	body   string
	score  int
}

func extractRedditPost(listing interface{}) (*redditPost, error) {
	children, err := getListingChildren(listing)
	if err != nil {
		return nil, fmt.Errorf("failed to extract post listing: %w", err)
	}
	if len(children) == 0 {
		return nil, fmt.Errorf("no post data found")
	}

	child, ok := children[0].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected post child structure")
	}
	data, ok := child["data"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected post data structure")
	}

	return &redditPost{
		title:       jsonString(data, "title"),
		selftext:    jsonString(data, "selftext"),
		score:       jsonInt(data, "score"),
		upvoteRatio: jsonFloat(data, "upvote_ratio"),
		numComments: jsonInt(data, "num_comments"),
		author:      jsonString(data, "author"),
		subreddit:   jsonString(data, "subreddit"),
	}, nil
}

func extractRedditComments(listing interface{}) []redditComment {
	children, err := getListingChildren(listing)
	if err != nil {
		return nil
	}

	var comments []redditComment
	for _, child := range children {
		if len(comments) >= 10 {
			break
		}
		childMap, ok := child.(map[string]interface{})
		if !ok {
			continue
		}
		data, ok := childMap["data"].(map[string]interface{})
		if !ok {
			continue
		}

		author := jsonString(data, "author")
		if author == "[deleted]" {
			continue
		}

		body := jsonString(data, "body")
		if body == "" {
			continue
		}

		comments = append(comments, redditComment{
			author: author,
			body:   body,
			score:  jsonInt(data, "score"),
		})
	}

	return comments
}

func getListingChildren(listing interface{}) ([]interface{}, error) {
	listingMap, ok := listing.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("listing is not an object")
	}
	dataMap, ok := listingMap["data"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("listing has no data field")
	}
	children, ok := dataMap["children"].([]interface{})
	if !ok {
		return nil, fmt.Errorf("listing has no children array")
	}
	return children, nil
}

func jsonString(m map[string]interface{}, key string) string {
	v, ok := m[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func jsonInt(m map[string]interface{}, key string) int {
	v, ok := m[key]
	if !ok {
		return 0
	}
	// JSON numbers are decoded as float64 by default.
	f, ok := v.(float64)
	if !ok {
		return 0
	}
	return int(f)
}

func jsonFloat(m map[string]interface{}, key string) float64 {
	v, ok := m[key]
	if !ok {
		return 0
	}
	f, ok := v.(float64)
	if !ok {
		return 0
	}
	return f
}
