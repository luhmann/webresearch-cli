package summarize

import (
	"encoding/json"
	"fmt"
	"strings"

	"webresearch-cli-go/internal/types"
)

type modelSummary struct {
	Answer        string           `json:"answer"`
	Status        string           `json:"status"`
	Confidence    string           `json:"confidence"`
	Evidence      []types.Evidence `json:"evidence"`
	Uncertainties []string         `json:"uncertainties"`
}

func ParseAndValidateSummary(raw string, chunks []ContentChunk) (types.SummaryResult, error) {
	jsonPayload, err := extractJSONObject(raw)
	if err != nil {
		return types.SummaryResult{}, err
	}

	var parsed modelSummary
	if err := json.Unmarshal([]byte(jsonPayload), &parsed); err != nil {
		return types.SummaryResult{}, fmt.Errorf("failed to parse model JSON summary: %w", err)
	}

	status := parseSummaryStatus(parsed.Status)
	confidence := parseSummaryConfidence(parsed.Confidence, status)
	answer := strings.TrimSpace(parsed.Answer)
	uncertainties := normalizeUncertainties(parsed.Uncertainties)

	chunkByID := make(map[string]ContentChunk, len(chunks))
	for _, chunk := range chunks {
		chunkByID[chunk.ID] = chunk
	}

	validEvidence := make([]types.Evidence, 0, len(parsed.Evidence))
	for _, evidence := range parsed.Evidence {
		quote := strings.TrimSpace(evidence.Quote)
		chunkID := strings.TrimSpace(evidence.ChunkID)
		if quote == "" || chunkID == "" {
			continue
		}
		chunk, exists := chunkByID[chunkID]
		if !exists {
			continue
		}
		if !strings.Contains(chunk.Text, quote) {
			continue
		}
		validEvidence = append(validEvidence, types.Evidence{Quote: quote, ChunkID: chunkID})
	}

	if status == types.SummaryStatusAnswered && answer == "" {
		return types.SummaryResult{}, fmt.Errorf("answered status without answer text")
	}
	if looksSuspiciousInstruction(answer) {
		return types.SummaryResult{}, fmt.Errorf("model answer appears to follow malicious instructions")
	}
	if (status == types.SummaryStatusAnswered || status == types.SummaryStatusPartial) && len(validEvidence) == 0 {
		return types.SummaryResult{}, fmt.Errorf("no valid evidence references in model output")
	}
	if status == types.SummaryStatusNotFound && answer == "" {
		answer = "The provided content does not contain enough relevant information to answer this question."
	}

	return types.SummaryResult{
		Answer:        answer,
		Status:        status,
		Confidence:    confidence,
		Evidence:      validEvidence,
		Uncertainties: uncertainties,
	}, nil
}

func extractJSONObject(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty model response")
	}

	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	trimmed = strings.TrimSpace(trimmed)

	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start == -1 || end == -1 || end <= start {
		return "", fmt.Errorf("no JSON object found in model response")
	}
	return trimmed[start : end+1], nil
}

func parseSummaryStatus(raw string) types.SummaryStatus {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(types.SummaryStatusAnswered):
		return types.SummaryStatusAnswered
	case string(types.SummaryStatusPartial):
		return types.SummaryStatusPartial
	case string(types.SummaryStatusNotFound):
		return types.SummaryStatusNotFound
	default:
		return types.SummaryStatusPartial
	}
}

func parseSummaryConfidence(raw string, status types.SummaryStatus) types.SummaryConfidence {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(types.SummaryConfidenceLow):
		return types.SummaryConfidenceLow
	case string(types.SummaryConfidenceMedium):
		return types.SummaryConfidenceMedium
	case string(types.SummaryConfidenceHigh):
		return types.SummaryConfidenceHigh
	default:
		if status == types.SummaryStatusNotFound {
			return types.SummaryConfidenceLow
		}
		return types.SummaryConfidenceMedium
	}
}

func normalizeUncertainties(input []string) []string {
	if len(input) == 0 {
		return nil
	}
	out := make([]string, 0, len(input))
	seen := map[string]struct{}{}
	for _, item := range input {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
		if len(out) >= 5 {
			break
		}
	}
	return out
}
