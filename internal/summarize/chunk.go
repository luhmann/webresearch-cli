package summarize

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	defaultMaxChunks        = 6
	chunkTargetChars        = 1200
	minChunkChars           = 220
	maxContextNeighbors     = 1
	suspiciousPenaltyFactor = 0.35
)

type ContentChunk struct {
	ID         string
	Text       string
	Score      float64
	Suspicious bool
	index      int
}

func SelectRelevantChunks(pageContent string, query string, maxChunks int) []ContentChunk {
	if strings.TrimSpace(pageContent) == "" {
		return nil
	}
	if maxChunks <= 0 {
		maxChunks = defaultMaxChunks
	}

	allChunks := chunkPageContent(pageContent)
	if len(allChunks) == 0 {
		return nil
	}

	queryTokens := tokenize(query)
	for i := range allChunks {
		score := chunkRelevanceScore(allChunks[i].Text, queryTokens)
		if allChunks[i].Suspicious {
			score *= suspiciousPenaltyFactor
		}
		allChunks[i].Score = score
	}

	scored := make([]ContentChunk, len(allChunks))
	copy(scored, allChunks)
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score == scored[j].Score {
			return scored[i].index < scored[j].index
		}
		return scored[i].Score > scored[j].Score
	})

	selectedIndices := map[int]struct{}{}
	for _, chunk := range scored {
		if len(selectedIndices) >= maxChunks {
			break
		}
		selectedIndices[chunk.index] = struct{}{}
	}

	for _, chunk := range scored {
		if len(selectedIndices) >= maxChunks {
			break
		}
		if _, exists := selectedIndices[chunk.index]; !exists && chunk.Score > 0 {
			selectedIndices[chunk.index] = struct{}{}
		}
	}

	if len(selectedIndices) == 0 {
		selectedIndices[0] = struct{}{}
	}

	neighbors := make(map[int]struct{}, len(selectedIndices)*(maxContextNeighbors*2+1))
	for idx := range selectedIndices {
		neighbors[idx] = struct{}{}
		for n := 1; n <= maxContextNeighbors; n++ {
			if idx-n >= 0 {
				neighbors[idx-n] = struct{}{}
			}
			if idx+n < len(allChunks) {
				neighbors[idx+n] = struct{}{}
			}
		}
	}

	ordered := make([]ContentChunk, 0, len(neighbors))
	for i := range allChunks {
		if _, keep := neighbors[i]; keep {
			ordered = append(ordered, allChunks[i])
		}
	}

	if len(ordered) > maxChunks {
		ordered = ordered[:maxChunks]
	}
	return ordered
}

func chunkPageContent(pageContent string) []ContentChunk {
	paragraphs := splitParagraphs(pageContent)
	if len(paragraphs) == 0 {
		return nil
	}

	chunks := make([]ContentChunk, 0, len(paragraphs))
	current := make([]string, 0, 8)
	currentLen := 0
	flush := func() {
		if len(current) == 0 {
			return
		}
		text := strings.Join(current, "\n\n")
		text = strings.TrimSpace(text)
		if text == "" {
			current = current[:0]
			currentLen = 0
			return
		}
		idx := len(chunks)
		chunks = append(chunks, ContentChunk{
			ID:         chunkID(idx),
			Text:       text,
			Suspicious: looksSuspiciousInstruction(text),
			index:      idx,
		})
		current = current[:0]
		currentLen = 0
	}

	for _, paragraph := range paragraphs {
		pLen := len([]rune(paragraph))
		if currentLen > 0 && currentLen+pLen > chunkTargetChars && currentLen >= minChunkChars {
			flush()
		}
		current = append(current, paragraph)
		currentLen += pLen
	}
	flush()

	return chunks
}

func splitParagraphs(pageContent string) []string {
	normalized := strings.ReplaceAll(pageContent, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	parts := strings.Split(normalized, "\n\n")
	paragraphs := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		paragraphs = append(paragraphs, trimmed)
	}
	return paragraphs
}

func chunkRelevanceScore(chunkText string, queryTokens map[string]struct{}) float64 {
	if strings.TrimSpace(chunkText) == "" {
		return 0
	}
	if len(queryTokens) == 0 {
		return 0.2
	}

	chunkTokens := tokenize(chunkText)
	if len(chunkTokens) == 0 {
		return 0
	}

	overlap := 0
	for token := range queryTokens {
		if _, exists := chunkTokens[token]; exists {
			overlap++
		}
	}

	overlapRatio := float64(overlap) / float64(len(queryTokens))
	coverageBoost := float64(overlap) / 12.0
	if coverageBoost > 0.5 {
		coverageBoost = 0.5
	}
	return overlapRatio + coverageBoost
}

func tokenize(s string) map[string]struct{} {
	result := map[string]struct{}{}
	builder := strings.Builder{}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			builder.WriteRune(r)
			continue
		}
		addToken(result, builder.String())
		builder.Reset()
	}
	addToken(result, builder.String())
	return result
}

func addToken(into map[string]struct{}, token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	if len(token) < 2 {
		return
	}
	if _, stop := stopWords[token]; stop {
		return
	}
	into[token] = struct{}{}
}

func chunkID(index int) string {
	return "chunk-" + strconv.Itoa(index+1)
}

var stopWords = map[string]struct{}{
	"a": {}, "an": {}, "the": {}, "and": {}, "or": {}, "of": {}, "to": {}, "in": {}, "on": {},
	"for": {}, "from": {}, "with": {}, "without": {}, "at": {}, "by": {}, "is": {}, "are": {},
	"was": {}, "were": {}, "be": {}, "been": {}, "it": {}, "this": {}, "that": {}, "these": {},
	"those": {}, "as": {}, "if": {}, "then": {}, "than": {}, "into": {}, "about": {}, "how": {},
	"what": {}, "when": {}, "where": {}, "which": {}, "who": {}, "why": {}, "can": {}, "could": {},
	"should": {}, "would": {}, "do": {}, "does": {}, "did": {}, "using": {}, "use": {}, "code": {},
}
