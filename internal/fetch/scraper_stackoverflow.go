package fetch

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

type stackOverflowScraper struct{}

var soQuestionIDRE = regexp.MustCompile(`^https?://(?:www\.)?stackoverflow\.com/questions/(\d+)`)

func (sc *stackOverflowScraper) Scrape(url string, httpClient *http.Client) (*ScrapeResult, error) {
	m := soQuestionIDRE.FindStringSubmatch(url)
	if m == nil {
		return nil, nil
	}
	questionID := m[1]

	apiKey := os.Getenv("STACKOVERFLOW_KEY")

	question, err := soFetchQuestion(httpClient, questionID, apiKey)
	if err != nil {
		return nil, fmt.Errorf("stackoverflow: fetch question: %w", err)
	}

	answers, err := soFetchAnswers(httpClient, questionID, apiKey)
	if err != nil {
		return nil, fmt.Errorf("stackoverflow: fetch answers: %w", err)
	}

	content := soFormatOutput(question, answers)

	return &ScrapeResult{
		Content: content,
		Method:  "stackoverflow-api",
	}, nil
}

// Stack Exchange API response types.

type soOwner struct {
	DisplayName string `json:"display_name"`
}

type soQuestion struct {
	Title        string   `json:"title"`
	Body         string   `json:"body"`
	Score        int      `json:"score"`
	ViewCount    int      `json:"view_count"`
	AnswerCount  int      `json:"answer_count"`
	Tags         []string `json:"tags"`
	Owner        soOwner  `json:"owner"`
	CreationDate int64    `json:"creation_date"`
}

type soAnswer struct {
	Body       string  `json:"body"`
	Score      int     `json:"score"`
	IsAccepted bool    `json:"is_accepted"`
	Owner      soOwner `json:"owner"`
}

type soQuestionsResponse struct {
	Items []soQuestion `json:"items"`
}

type soAnswersResponse struct {
	Items []soAnswer `json:"items"`
}

func soFetchQuestion(httpClient *http.Client, id, apiKey string) (*soQuestion, error) {
	apiURL := fmt.Sprintf(
		"https://api.stackexchange.com/2.3/questions/%s?site=stackoverflow&filter=withbody&order=desc&sort=activity",
		id,
	)
	if apiKey != "" {
		apiURL += "&key=" + url.QueryEscape(apiKey)
	}

	body, err := soDoRequest(httpClient, apiURL)
	if err != nil {
		return nil, err
	}

	var resp soQuestionsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode question response: %w", err)
	}
	if len(resp.Items) == 0 {
		return nil, fmt.Errorf("question %s not found", id)
	}
	return &resp.Items[0], nil
}

func soFetchAnswers(httpClient *http.Client, id, apiKey string) ([]soAnswer, error) {
	apiURL := fmt.Sprintf(
		"https://api.stackexchange.com/2.3/questions/%s/answers?site=stackoverflow&filter=withbody&order=desc&sort=votes",
		id,
	)
	if apiKey != "" {
		apiURL += "&key=" + url.QueryEscape(apiKey)
	}

	body, err := soDoRequest(httpClient, apiURL)
	if err != nil {
		return nil, err
	}

	var resp soAnswersResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode answers response: %w", err)
	}
	return resp.Items, nil
}

func soDoRequest(httpClient *http.Client, apiURL string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("User-Agent", "webresearch-cli/0.1")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status %d", resp.StatusCode)
	}

	var reader io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("gzip init: %w", err)
		}
		defer gz.Close()
		reader = gz
	}

	data, err := io.ReadAll(io.LimitReader(reader, 4_000_000))
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	return data, nil
}

func soFormatOutput(q *soQuestion, answers []soAnswer) string {
	var b strings.Builder

	created := time.Unix(q.CreationDate, 0).UTC().Format("2006-01-02 15:04 UTC")

	fmt.Fprintf(&b, "# %s\n", q.Title)
	fmt.Fprintf(&b, "**Score:** %d | **Views:** %d | **Answers:** %d | **Tags:** %s\n",
		q.Score, q.ViewCount, q.AnswerCount, strings.Join(q.Tags, ", "))
	fmt.Fprintf(&b, "**Asked by:** %s | **Created:** %s\n", q.Owner.DisplayName, created)

	b.WriteString("\n## Question\n")
	b.WriteString(stripHTML(q.Body))
	b.WriteString("\n")

	// Sort: accepted answer first, then by score (API already sorts by votes).
	ordered := make([]soAnswer, 0, len(answers))
	var rest []soAnswer
	for i := range answers {
		if answers[i].IsAccepted {
			ordered = append(ordered, answers[i])
		} else {
			rest = append(rest, answers[i])
		}
	}
	ordered = append(ordered, rest...)

	// Show up to 5 answers.
	limit := 5
	if len(ordered) < limit {
		limit = len(ordered)
	}

	answerNum := 0
	for i := 0; i < limit; i++ {
		a := ordered[i]
		b.WriteString("\n")
		if a.IsAccepted {
			fmt.Fprintf(&b, "## Accepted Answer (score: %d)\n", a.Score)
		} else {
			answerNum++
			fmt.Fprintf(&b, "## Answer %d (score: %d)\n", answerNum, a.Score)
		}
		fmt.Fprintf(&b, "**By:** %s\n", a.Owner.DisplayName)
		b.WriteString(stripHTML(a.Body))
		b.WriteString("\n")
	}

	return b.String()
}
