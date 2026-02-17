package fetch

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// youtubeScraper extracts video metadata via oEmbed and transcripts via yt-dlp.
type youtubeScraper struct{}

// oEmbedResponse represents the relevant parts of the YouTube oEmbed response.
type oEmbedResponse struct {
	Title      string `json:"title"`
	AuthorName string `json:"author_name"`
	AuthorURL  string `json:"author_url"`
}

func (s *youtubeScraper) Scrape(rawURL string, httpClient *http.Client) (*ScrapeResult, error) {
	videoID := extractVideoID(rawURL)
	if videoID == "" {
		return nil, nil
	}

	// Stage 1: Fetch metadata via oEmbed.
	meta, err := fetchOEmbed(videoID, httpClient)
	if err != nil {
		return nil, fmt.Errorf("youtube: oEmbed request failed: %w", err)
	}

	// Stage 2: Attempt transcript via yt-dlp.
	transcript, err := fetchTranscript(videoID)
	if err != nil {
		// Graceful degradation: return metadata without transcript.
		content := formatWithoutTranscript(meta, videoID)
		return &ScrapeResult{
			Content: content,
			Method:  "youtube-oembed",
		}, nil
	}

	content := formatWithTranscript(meta, videoID, transcript)
	return &ScrapeResult{
		Content: content,
		Method:  "youtube-ytdlp",
	}, nil
}

var validVideoIDRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

// extractVideoID parses the video ID from various YouTube URL formats.
func extractVideoID(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}

	host := strings.ToLower(parsed.Hostname())

	var id string

	isYT := host == "youtube.com" || host == "www.youtube.com" || host == "m.youtube.com"

	switch {
	case isYT && parsed.Path == "/watch":
		id = parsed.Query().Get("v")
	case isYT && strings.HasPrefix(parsed.Path, "/shorts/"):
		id = strings.TrimSuffix(strings.TrimPrefix(parsed.Path, "/shorts/"), "/")
	case host == "youtu.be":
		id = strings.TrimSuffix(strings.TrimPrefix(parsed.Path, "/"), "/")
	}

	if !validVideoIDRE.MatchString(id) {
		return ""
	}
	return id
}

// fetchOEmbed retrieves video metadata from the YouTube oEmbed endpoint.
func fetchOEmbed(videoID string, httpClient *http.Client) (*oEmbedResponse, error) {
	oembedURL := fmt.Sprintf(
		"https://www.youtube.com/oembed?url=%s&format=json",
		url.QueryEscape(fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)),
	)

	resp, err := httpClient.Get(oembedURL)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1_000_000))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var meta oEmbedResponse
	if err := json.Unmarshal(body, &meta); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	return &meta, nil
}

// fetchTranscript uses yt-dlp to download subtitles and returns cleaned transcript text.
func fetchTranscript(videoID string) (string, error) {
	// Check if yt-dlp is available.
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return "", fmt.Errorf("yt-dlp not installed: %w", err)
	}

	// Create temp directory for subtitle files.
	tempDir, err := os.MkdirTemp("", "webresearch-ytdlp-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer os.RemoveAll(tempDir)

	videoURL := fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)

	// Run yt-dlp with a 30-second timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "yt-dlp",
		"--skip-download",
		"--write-subs",
		"--write-auto-subs",
		"--sub-langs", "en.*,-live_chat",
		"--sub-format", "vtt",
		"-o", filepath.Join(tempDir, "%(id)s"),
		videoURL,
	)

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("yt-dlp execution failed: %w", err)
	}

	// Find the .vtt file in the temp directory.
	vttPath, err := findVTTFile(tempDir)
	if err != nil {
		return "", err
	}

	// Read and parse the VTT file.
	vttData, err := os.ReadFile(vttPath)
	if err != nil {
		return "", fmt.Errorf("failed to read VTT file: %w", err)
	}

	return parseVTT(string(vttData)), nil
}

// findVTTFile locates the first .vtt file in the given directory.
func findVTTFile(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("failed to read temp dir: %w", err)
	}

	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".vtt") {
			return filepath.Join(dir, entry.Name()), nil
		}
	}

	return "", fmt.Errorf("no VTT subtitle file found")
}

// vttTimestampRegexp matches VTT timestamp lines like "00:00:01.234 --> 00:00:05.678".
var vttTimestampRegexp = regexp.MustCompile(`^\d{2}:\d{2}:\d{2}\.\d{3}\s+-->\s+\d{2}:\d{2}:\d{2}\.\d{3}`)

// vttTagRegexp matches VTT formatting tags like <c>, </c>, <00:00:01.234>, etc.
var vttTagRegexp = regexp.MustCompile(`<[^>]+>`)

// parseVTT strips VTT formatting and returns clean deduplicated transcript text.
func parseVTT(vtt string) string {
	scanner := bufio.NewScanner(strings.NewReader(vtt))

	var lines []string
	prevLine := ""

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		// Skip WEBVTT header and related metadata.
		if line == "WEBVTT" || strings.HasPrefix(line, "Kind:") || strings.HasPrefix(line, "Language:") {
			continue
		}

		// Skip empty lines.
		if line == "" {
			continue
		}

		// Skip timestamp lines.
		if vttTimestampRegexp.MatchString(line) {
			continue
		}

		// Skip cue identifiers (numeric lines before timestamps).
		if isNumericLine(line) {
			continue
		}

		// Remove VTT formatting tags.
		line = vttTagRegexp.ReplaceAllString(line, "")
		line = strings.TrimSpace(line)

		if line == "" {
			continue
		}

		// Deduplicate consecutive identical lines.
		if line == prevLine {
			continue
		}

		lines = append(lines, line)
		prevLine = line
	}

	return strings.Join(lines, "\n")
}

// isNumericLine checks if a line contains only digits (VTT cue identifier).
func isNumericLine(line string) bool {
	for _, r := range line {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(line) > 0
}

func formatWithTranscript(meta *oEmbedResponse, videoID, transcript string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n", meta.Title)
	fmt.Fprintf(&sb, "**Channel:** %s\n", meta.AuthorName)
	fmt.Fprintf(&sb, "**URL:** https://www.youtube.com/watch?v=%s\n", videoID)
	fmt.Fprintf(&sb, "\n## Transcript\n%s\n", transcript)
	return sb.String()
}

func formatWithoutTranscript(meta *oEmbedResponse, videoID string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n", meta.Title)
	fmt.Fprintf(&sb, "**Channel:** %s\n", meta.AuthorName)
	fmt.Fprintf(&sb, "**URL:** https://www.youtube.com/watch?v=%s\n", videoID)
	fmt.Fprintf(&sb, "\n*Transcript unavailable (yt-dlp not installed)*\n")
	return sb.String()
}
