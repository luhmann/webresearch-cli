package summarize

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"webresearch-cli-go/internal/types"
)

const (
	ModelName = "claude-haiku-4-5-20251001"
	apiURL    = "https://api.anthropic.com/v1/messages"
)

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 35 * time.Second},
	}
}

type requestBody struct {
	Model       string `json:"model"`
	MaxTokens   int    `json:"max_tokens"`
	Temperature int    `json:"temperature"`
	System      string `json:"system,omitempty"`
	Messages    []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

type responseBody struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) Summarize(query string, pageContent string, explicitKey string) (types.SummaryResult, error) {
	apiKey := strings.TrimSpace(explicitKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
	}
	if apiKey == "" {
		return types.SummaryResult{}, fmt.Errorf("missing Anthropic API key; set ANTHROPIC_API_KEY or use --anthropic-key")
	}

	chunks := SelectRelevantChunks(pageContent, query, defaultMaxChunks)
	if len(chunks) == 0 {
		return fallbackSummary("no relevant content chunks available", nil, 0), nil
	}

	prompt := BuildPrompt(chunks, query)
	start := time.Now()
	modelText, err := c.requestSummary(prompt, apiKey)
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		fallback := fallbackSummary(err.Error(), chunks, latencyMs)
		return fallback, nil
	}

	summary, err := ParseAndValidateSummary(modelText, chunks)
	if err != nil {
		fallback := fallbackSummary(err.Error(), chunks, latencyMs)
		return fallback, nil
	}

	summary.ChunksConsidered = len(chunks)
	summary.ModelLatencyMs = latencyMs
	return summary, nil
}

func (c *Client) requestSummary(prompt string, apiKey string) (string, error) {
	body := requestBody{
		Model:       ModelName,
		MaxTokens:   700,
		Temperature: 0,
		System:      "You are a secure research assistant.",
	}
	body.Messages = append(body.Messages, struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}{
		Role:    "user",
		Content: prompt,
	})

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("failed to serialize anthropic request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, apiURL, bytes.NewReader(jsonBody))
	if err != nil {
		return "", fmt.Errorf("failed to create anthropic request: %w", err)
	}

	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("anthropic request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return "", fmt.Errorf("failed to read anthropic response: %w", err)
	}

	if resp.StatusCode >= http.StatusBadRequest {
		var parsedErr responseBody
		if json.Unmarshal(respBody, &parsedErr) == nil && parsedErr.Error != nil {
			return "", fmt.Errorf(
				"anthropic request failed (%d): %s",
				resp.StatusCode,
				parsedErr.Error.Message,
			)
		}
		return "", fmt.Errorf(
			"anthropic request failed (%d): %s",
			resp.StatusCode,
			truncate(string(respBody), 300),
		)
	}

	var parsed responseBody
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("failed to parse anthropic response: %w", err)
	}

	parts := make([]string, 0, len(parsed.Content))
	for _, block := range parsed.Content {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			parts = append(parts, strings.TrimSpace(block.Text))
		}
	}

	if len(parts) == 0 {
		return "", fmt.Errorf("anthropic response contained no text")
	}

	return strings.Join(parts, "\n"), nil
}

func fallbackSummary(reason string, chunks []ContentChunk, latencyMs int64) types.SummaryResult {
	if len(chunks) == 0 {
		return types.SummaryResult{
			Answer:           "The provided content does not contain enough relevant information to answer this question.",
			Status:           types.SummaryStatusNotFound,
			Confidence:       types.SummaryConfidenceLow,
			FallbackUsed:     true,
			Uncertainties:    []string{normalizeFallbackReason(reason)},
			ChunksConsidered: 0,
			ModelLatencyMs:   latencyMs,
		}
	}

	best := chunks[0]
	fallbackText := extractFallbackText(best.Text)
	evidenceQuote := fallbackEvidenceQuote(best.Text)

	status := types.SummaryStatusPartial
	if fallbackText == "" {
		status = types.SummaryStatusNotFound
		fallbackText = "The provided content does not contain enough relevant information to answer this question."
	}

	evidence := []types.Evidence{}
	if evidenceQuote != "" {
		evidence = append(evidence, types.Evidence{Quote: evidenceQuote, ChunkID: best.ID})
	}

	return types.SummaryResult{
		Answer:           fallbackText,
		Status:           status,
		Confidence:       types.SummaryConfidenceLow,
		Evidence:         evidence,
		Uncertainties:    []string{normalizeFallbackReason(reason)},
		FallbackUsed:     true,
		ChunksConsidered: len(chunks),
		ModelLatencyMs:   latencyMs,
	}
}

func extractFallbackText(chunkText string) string {
	trimmed := strings.TrimSpace(chunkText)
	if trimmed == "" {
		return ""
	}
	parts := splitIntoSentences(trimmed)
	selected := make([]string, 0, 2)
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		selected = append(selected, part)
		if len(selected) == 2 {
			break
		}
	}
	if len(selected) == 0 {
		selected = append(selected, trimmed)
	}
	text := strings.Join(selected, " ")
	return truncateRunes(text, 420)
}

func fallbackEvidenceQuote(chunkText string) string {
	trimmed := strings.TrimSpace(chunkText)
	if trimmed == "" {
		return ""
	}
	return truncateRunes(trimmed, 180)
}

func normalizeFallbackReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "Could not validate model output against source chunks."
	}
	if len(reason) > 240 {
		reason = reason[:240]
	}
	return reason
}

func splitIntoSentences(input string) []string {
	if strings.TrimSpace(input) == "" {
		return nil
	}

	out := make([]string, 0, 6)
	start := 0
	runes := []rune(input)
	for i, r := range runes {
		if r != '.' && r != '!' && r != '?' {
			continue
		}
		segment := strings.TrimSpace(string(runes[start : i+1]))
		if segment != "" {
			out = append(out, segment)
		}
		start = i + 1
	}
	if start < len(runes) {
		tail := strings.TrimSpace(string(runes[start:]))
		if tail != "" {
			out = append(out, tail)
		}
	}
	return out
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
