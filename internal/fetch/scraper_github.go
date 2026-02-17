package fetch

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type githubScraper struct{}

// response structs for GitHub API v3

type ghRepo struct {
	FullName    string     `json:"full_name"`
	Description string     `json:"description"`
	Language    string     `json:"language"`
	Stars       int        `json:"stargazers_count"`
	Forks       int        `json:"forks_count"`
	OpenIssues  int        `json:"open_issues_count"`
	License     *ghLicense `json:"license"`
	PushedAt    string     `json:"pushed_at"`
}

type ghLicense struct {
	Name string `json:"name"`
}

type ghReadme struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

type ghUser struct {
	Login string `json:"login"`
}

type ghLabel struct {
	Name string `json:"name"`
}

type ghIssue struct {
	Title     string    `json:"title"`
	Number    int       `json:"number"`
	State     string    `json:"state"`
	User      ghUser    `json:"user"`
	CreatedAt string    `json:"created_at"`
	Comments  int       `json:"comments"`
	Labels    []ghLabel `json:"labels"`
	Body      string    `json:"body"`
}

type ghComment struct {
	User      ghUser `json:"user"`
	CreatedAt string `json:"created_at"`
	Body      string `json:"body"`
}

func (g *githubScraper) Scrape(rawURL string, httpClient *http.Client) (*ScrapeResult, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil
	}
	if !strings.EqualFold(parsed.Hostname(), "github.com") {
		return nil, nil
	}

	// Parse path segments: /owner/repo[/issues|pull/N]
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(segments) < 2 {
		return nil, nil
	}

	owner := segments[0]
	repo := segments[1]

	switch {
	case len(segments) == 2:
		return g.scrapeRepo(httpClient, owner, repo)
	case len(segments) == 4 && (segments[2] == "issues" || segments[2] == "pull"):
		number, convErr := strconv.Atoi(segments[3])
		if convErr != nil {
			return nil, fmt.Errorf("github: invalid issue/PR number %q", segments[3])
		}
		return g.scrapeIssue(httpClient, owner, repo, number)
	default:
		return nil, nil
	}
}

func (g *githubScraper) scrapeRepo(httpClient *http.Client, owner, repo string) (*ScrapeResult, error) {
	var repoData ghRepo
	if err := ghAPIGet(httpClient, fmt.Sprintf("/repos/%s/%s", owner, repo), &repoData); err != nil {
		return nil, fmt.Errorf("github: failed to fetch repo %s/%s: %w", owner, repo, err)
	}

	licenseName := "None"
	if repoData.License != nil && repoData.License.Name != "" {
		licenseName = repoData.License.Name
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n", repoData.FullName)
	fmt.Fprintf(&sb, "%s\n\n", repoData.Description)
	fmt.Fprintf(&sb, "**Language:** %s | **Stars:** %d | **Forks:** %d | **Open Issues:** %d\n",
		repoData.Language, repoData.Stars, repoData.Forks, repoData.OpenIssues)
	fmt.Fprintf(&sb, "**License:** %s | **Last pushed:** %s\n", licenseName, repoData.PushedAt)

	// Fetch README (best effort — skip on error).
	var readme ghReadme
	if err := ghAPIGet(httpClient, fmt.Sprintf("/repos/%s/%s/readme", owner, repo), &readme); err == nil {
		decoded, decErr := base64.StdEncoding.DecodeString(
			strings.ReplaceAll(readme.Content, "\n", ""),
		)
		if decErr == nil {
			fmt.Fprintf(&sb, "\n## README\n%s\n", strings.TrimSpace(string(decoded)))
		}
	}

	return &ScrapeResult{Content: sb.String(), Method: "github-api"}, nil
}

func (g *githubScraper) scrapeIssue(httpClient *http.Client, owner, repo string, number int) (*ScrapeResult, error) {
	var issue ghIssue
	apiPath := fmt.Sprintf("/repos/%s/%s/issues/%d", owner, repo, number)
	if err := ghAPIGet(httpClient, apiPath, &issue); err != nil {
		return nil, fmt.Errorf("github: failed to fetch issue #%d in %s/%s: %w", number, owner, repo, err)
	}

	labels := make([]string, len(issue.Labels))
	for i, l := range issue.Labels {
		labels[i] = l.Name
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s (#%d)\n", issue.Title, issue.Number)
	fmt.Fprintf(&sb, "**State:** %s | **Author:** %s | **Created:** %s | **Comments:** %d\n",
		issue.State, issue.User.Login, issue.CreatedAt, issue.Comments)
	fmt.Fprintf(&sb, "**Labels:** %s\n\n", strings.Join(labels, ", "))
	fmt.Fprintf(&sb, "%s\n", issue.Body)

	// Fetch comments (limit to first 20).
	var comments []ghComment
	commentsPath := fmt.Sprintf("/repos/%s/%s/issues/%d/comments?per_page=20", owner, repo, number)
	if err := ghAPIGet(httpClient, commentsPath, &comments); err == nil && len(comments) > 0 {
		sb.WriteString("\n## Comments\n")
		for _, c := range comments {
			fmt.Fprintf(&sb, "### %s (%s)\n%s\n\n", c.User.Login, c.CreatedAt, c.Body)
		}
	}

	return &ScrapeResult{Content: sb.String(), Method: "github-api"}, nil
}

// ghAPIGet performs a GET request against the GitHub REST API v3 and decodes
// the JSON response into dest.
func ghAPIGet(httpClient *http.Client, path string, dest interface{}) error {
	apiURL := "https://api.github.com" + path

	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("User-Agent", "webresearch-cli/0.1")

	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4_000_000))
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("not found: %s", path)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	if err := json.Unmarshal(body, dest); err != nil {
		return fmt.Errorf("failed to decode response: %w", err)
	}

	return nil
}
