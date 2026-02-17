package fetch

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type hackerNewsScraper struct{}

type hnItem struct {
	Title   string `json:"title"`
	Text    string `json:"text"`
	URL     string `json:"url"`
	Score   int    `json:"score"`
	By      string `json:"by"`
	Time    int64  `json:"time"`
	Kids    []int  `json:"kids"`
	Type    string `json:"type"`
	Dead    bool   `json:"dead"`
	Deleted bool   `json:"deleted"`
}

func (h *hackerNewsScraper) Scrape(rawURL string, httpClient *http.Client) (*ScrapeResult, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil
	}
	if parsed.Hostname() != "news.ycombinator.com" {
		return nil, nil
	}
	itemID := parsed.Query().Get("id")
	if itemID == "" {
		return nil, nil
	}

	// Fetch the main item.
	item, err := hnFetchItem(httpClient, itemID)
	if err != nil {
		return nil, fmt.Errorf("hackernews: failed to fetch item %s: %w", itemID, err)
	}

	// Fetch top-level comments concurrently (limit to 15).
	kids := item.Kids
	if len(kids) > 15 {
		kids = kids[:15]
	}

	type indexedComment struct {
		index int
		item  *hnItem
	}

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		comments []indexedComment
	)

	for i, kidID := range kids {
		wg.Add(1)
		go func(idx, id int) {
			defer wg.Done()
			comment, fetchErr := hnFetchItem(httpClient, fmt.Sprintf("%d", id))
			if fetchErr != nil {
				return
			}
			if comment.Dead || comment.Deleted {
				return
			}
			mu.Lock()
			comments = append(comments, indexedComment{index: idx, item: comment})
			mu.Unlock()
		}(i, kidID)
	}
	wg.Wait()

	// Sort comments by original order.
	sortedComments := make([]*hnItem, 0, len(comments))
	{
		ordered := make(map[int]*hnItem, len(comments))
		for _, c := range comments {
			ordered[c.index] = c.item
		}
		for i := 0; i < len(kids); i++ {
			if c, ok := ordered[i]; ok {
				sortedComments = append(sortedComments, c)
			}
		}
	}

	// Build output.
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n", item.Title)
	fmt.Fprintf(&sb, "**Score:** %d | **By:** %s | **Posted:** %s\n",
		item.Score, item.By, hnFormatTime(item.Time))

	if item.URL != "" {
		fmt.Fprintf(&sb, "**Link:** %s\n", item.URL)
	}

	if item.Text != "" {
		fmt.Fprintf(&sb, "\n%s\n", stripHTML(item.Text))
	}

	if len(item.Kids) > 0 {
		fmt.Fprintf(&sb, "\n## Comments (%d total)\n", len(item.Kids))
		for _, c := range sortedComments {
			fmt.Fprintf(&sb, "\n### %s (%s)\n", c.By, hnFormatTime(c.Time))
			fmt.Fprintf(&sb, "%s\n", stripHTML(c.Text))
			sb.WriteString("\n---\n")
		}
	}

	return &ScrapeResult{Content: sb.String(), Method: "hackernews-api"}, nil
}

// hnFetchItem retrieves a single item from the Hacker News Firebase API.
func hnFetchItem(httpClient *http.Client, id string) (*hnItem, error) {
	apiURL := fmt.Sprintf("https://hacker-news.firebaseio.com/v0/item/%s.json", id)

	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", "webresearch-cli/0.1")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var item hnItem
	if err := json.Unmarshal(body, &item); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &item, nil
}

// hnFormatTime converts a Unix timestamp to a human-readable string.
func hnFormatTime(unix int64) string {
	return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04 UTC")
}
