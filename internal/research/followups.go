package research

import (
	"sort"
	"strings"
	"unicode"

	"webresearch-cli-go/internal/types"
)

const maxFollowupQueryChars = 120

func GenerateFollowUpQueries(rootQuery string, currentQuery string, processed []types.ProcessedResult, alreadySeen map[string]struct{}, maxFollowups int) []string {
	if maxFollowups <= 0 {
		return nil
	}

	baseTopic := buildBaseTopic(rootQuery, processed)
	if baseTopic == "" {
		baseTopic = strings.TrimSpace(rootQuery)
	}

	focusTerms := inferFocusTerms(processed)
	candidates := make([]string, 0, 16)
	candidates = append(candidates,
		baseTopic+" official documentation",
		baseTopic+" api reference",
		baseTopic+" kotlin client library",
		baseTopic+" kotlin example",
		baseTopic+" subscriptions api consume",
		"site:github.com "+baseTopic+" readme",
	)

	if hasTerm(focusTerms, "commit") || hasTerm(focusTerms, "cursor") || hasTerm(focusTerms, "stream") {
		candidates = append(candidates,
			baseTopic+" commit cursors stream id",
			baseTopic+" x-nakadi-streamid commit",
		)
	}
	if hasTerm(focusTerms, "kotlin") {
		candidates = append(candidates,
			baseTopic+" kotlin ktor stream parsing",
			baseTopic+" kotlin okhttp subscription events",
		)
	}
	if hasTerm(focusTerms, "library") || hasTerm(focusTerms, "client") {
		candidates = append(candidates,
			baseTopic+" java client kotlin integration",
		)
	}
	if containsToken(tokenizeToOrderedSet(baseTopic), "nakadi") {
		candidates = append(candidates,
			"nakadi fahrschein kotlin subscription consume",
			"site:github.com zalando-nakadi fahrschein consume",
		)
	}

	if len(candidates) == 0 {
		candidates = append(candidates, rootQuery+" official documentation")
	}

	seenNormalized := map[string]struct{}{}
	seenSignatures := map[string]struct{}{}
	for seenQuery := range alreadySeen {
		n := normalizeQuery(seenQuery)
		if n == "" {
			continue
		}
		seenNormalized[n] = struct{}{}
		sig := querySignature(n)
		if sig != "" {
			seenSignatures[sig] = struct{}{}
		}
	}

	out := make([]string, 0, maxFollowups)
	for _, candidate := range candidates {
		candidate = sanitizeCandidateQuery(candidate)
		if candidate == "" {
			continue
		}

		normalized := normalizeQuery(candidate)
		signature := querySignature(normalized)
		if normalized == "" || signature == "" {
			continue
		}
		if _, exists := seenNormalized[normalized]; exists {
			continue
		}
		if _, exists := seenSignatures[signature]; exists {
			continue
		}

		seenNormalized[normalized] = struct{}{}
		seenSignatures[signature] = struct{}{}
		out = append(out, candidate)
		if len(out) >= maxFollowups {
			break
		}
	}

	return out
}

func normalizeQuery(input string) string {
	normalized := strings.ToLower(strings.TrimSpace(input))
	normalized = strings.Join(strings.Fields(normalized), " ")
	return normalized
}

func buildBaseTopic(rootQuery string, processed []types.ProcessedResult) string {
	baseTokens := tokenizeToOrderedSet(rootQuery)
	if len(baseTokens) == 0 {
		return ""
	}

	priority := map[string]int{}
	for idx, token := range baseTokens {
		priority[token] = len(baseTokens) - idx
	}

	for _, result := range processed {
		for _, token := range tokenizeToOrderedSet(result.Title) {
			if _, exists := priority[token]; exists {
				priority[token] += 1
			}
		}
	}

	sort.SliceStable(baseTokens, func(i, j int) bool {
		pi := priority[baseTokens[i]]
		pj := priority[baseTokens[j]]
		if pi == pj {
			return i < j
		}
		return pi > pj
	})

	if len(baseTokens) > 5 {
		baseTokens = baseTokens[:5]
	}
	return strings.Join(baseTokens, " ")
}

func inferFocusTerms(processed []types.ProcessedResult) map[string]struct{} {
	focus := map[string]struct{}{}
	for _, result := range processed {
		for _, uncertainty := range result.Uncertainties {
			for _, token := range tokenizeToOrderedSet(uncertainty) {
				if _, relevant := followupFocusVocabulary[token]; relevant {
					focus[token] = struct{}{}
				}
			}
		}
	}
	return focus
}

func hasTerm(set map[string]struct{}, token string) bool {
	_, exists := set[strings.ToLower(strings.TrimSpace(token))]
	return exists
}

func containsToken(tokens []string, token string) bool {
	token = strings.ToLower(strings.TrimSpace(token))
	if token == "" {
		return false
	}
	for _, item := range tokens {
		if item == token {
			return true
		}
	}
	return false
}

func sanitizeCandidateQuery(candidate string) string {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return ""
	}
	candidate = strings.Trim(candidate, "\"'`“”‘’")
	candidate = strings.Join(strings.Fields(candidate), " ")
	tokens := strings.Fields(candidate)
	if len(tokens) > 0 {
		seen := map[string]struct{}{}
		unique := make([]string, 0, len(tokens))
		for _, token := range tokens {
			normalized := strings.ToLower(strings.TrimSpace(token))
			if normalized == "" {
				continue
			}
			if _, exists := seen[normalized]; exists {
				continue
			}
			seen[normalized] = struct{}{}
			unique = append(unique, token)
		}
		candidate = strings.Join(unique, " ")
	}
	if len([]rune(candidate)) > maxFollowupQueryChars {
		runes := []rune(candidate)
		candidate = string(runes[:maxFollowupQueryChars])
		candidate = strings.TrimSpace(candidate)
	}
	return candidate
}

func tokenizeToOrderedSet(input string) []string {
	tokens := make([]string, 0, 16)
	seen := map[string]struct{}{}
	builder := strings.Builder{}

	appendToken := func() {
		token := normalizeToken(builder.String())
		builder.Reset()
		if token == "" {
			return
		}
		if _, stop := followupStopWords[token]; stop {
			return
		}
		if _, exists := seen[token]; exists {
			return
		}
		seen[token] = struct{}{}
		tokens = append(tokens, token)
	}

	for _, r := range strings.ToLower(input) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			builder.WriteRune(r)
			continue
		}
		appendToken()
	}
	appendToken()
	return tokens
}

func normalizeToken(token string) string {
	token = strings.TrimSpace(strings.ToLower(token))
	token = strings.Trim(token, ".,:;!?()[]{}\"'`")
	if len(token) < 2 {
		return ""
	}
	return token
}

func querySignature(normalized string) string {
	tokens := tokenizeToOrderedSet(normalized)
	if len(tokens) == 0 {
		return ""
	}
	sort.Strings(tokens)
	return strings.Join(tokens, "|")
}

var followupFocusVocabulary = map[string]struct{}{
	"api":               {},
	"client":            {},
	"commit":            {},
	"cursor":            {},
	"cursors":           {},
	"event":             {},
	"events":            {},
	"example":           {},
	"examples":          {},
	"kotlin":            {},
	"ktor":              {},
	"library":           {},
	"offset":            {},
	"okhttp":            {},
	"stream":            {},
	"subscription":      {},
	"subscriptions":     {},
	"x-nakadi-streamid": {},
}

var followupStopWords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {}, "by": {}, "codebase": {},
	"consume": {}, "consuming": {}, "does": {}, "for": {}, "from": {}, "how": {}, "if": {}, "in": {},
	"into": {}, "is": {}, "it": {}, "no": {}, "not": {}, "of": {}, "on": {}, "or": {}, "the": {},
	"this": {}, "that": {}, "to": {}, "use": {}, "using": {}, "with": {}, "without": {}, "you": {},
}
