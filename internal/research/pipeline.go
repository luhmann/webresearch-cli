package research

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"webresearch-cli-go/internal/search"
	"webresearch-cli-go/internal/types"
)

const rawFallbackChars = 2000

type Mode string

const (
	ModeStandard    Mode = "standard"
	ModeInvestigate Mode = "investigate"
)

type RunOptions struct {
	Mode          Mode
	Query         string
	SearchOptions search.Options
	AnthropicKey  string
	NoSummarize   bool
	Results       int
	RoundResults  int
	MaxRounds     int
	TimeBudgetSec int
	IncludeSites  []string
	ExcludeSites  []string
	DirectURLs    []string
	Debug         bool
	Debugf        func(format string, args ...any)
}

type RunStats struct {
	ResultsRequested int
	RawResults       int
	ResultsDeduped   int
	DomainsSeen      []string
	ChunksConsidered int
	FallbackUsed     int
	ModelLatencyMs   int64
	RoundsExecuted   int
	FollowupQueries  []string
	Conflicts        []types.SourceConflict
	Provider         string
	Model            string
}

type RunResult struct {
	Processed []types.ProcessedResult
	Stats     RunStats
}

type domainQuality struct {
	Answered int
	Partial  int
	NotFound int
	Fallback int
}

type SearchClient interface {
	Search(query string, count int, opts search.Options) ([]types.SearchResult, error)
	SearchWithResult(query string, count int, opts search.Options) (search.Result, error)
}

type FetchClient interface {
	Fetch(urlStr string) (string, error)
}

type SummarizeClient interface {
	Summarize(query string, pageContent string, explicitKey string) (types.SummaryResult, error)
}

type Pipeline struct {
	searchClient    SearchClient
	fetchClient     FetchClient
	summarizeClient SummarizeClient
}

func NewPipeline(searchClient SearchClient, fetchClient FetchClient, summarizeClient SummarizeClient) *Pipeline {
	return &Pipeline{
		searchClient:    searchClient,
		fetchClient:     fetchClient,
		summarizeClient: summarizeClient,
	}
}

func (p *Pipeline) Run(opts RunOptions) (RunResult, error) {
	if strings.TrimSpace(opts.Query) == "" {
		return RunResult{}, fmt.Errorf("query is required")
	}
	if opts.Results <= 0 {
		opts.Results = 8
	}
	if opts.RoundResults <= 0 {
		opts.RoundResults = opts.Results
	}
	if opts.MaxRounds <= 0 {
		opts.MaxRounds = 1
	}
	if opts.Mode == ModeStandard {
		opts.MaxRounds = 1
	}
	if opts.TimeBudgetSec <= 0 {
		opts.TimeBudgetSec = 120
	}

	deadline := time.Now().Add(time.Duration(opts.TimeBudgetSec) * time.Second)
	stats := RunStats{}
	processed := make([]types.ProcessedResult, 0)
	seenURLs := map[string]struct{}{}
	domainSet := map[string]struct{}{}
	domainQualityByDomain := map[string]*domainQuality{}

	if len(opts.DirectURLs) > 0 {
		stats.ResultsRequested = len(opts.DirectURLs)
		rawResults := buildResultsFromURLs(opts.DirectURLs)
		postProcessed, postStats := search.PostProcessResultsWithStats(rawResults, search.PostProcessOptions{
			IncludeSites: opts.IncludeSites,
			ExcludeSites: opts.ExcludeSites,
			MaxResults:   0,
		})
		mergeDomainSet(domainSet, postStats.DomainsSeen)
		stats.ResultsDeduped += postStats.DedupedCount
		stats.RawResults += len(rawResults)
		stats.RoundsExecuted = 1

		newResults := uniqueByURL(postProcessed, seenURLs)
		roundProcessed, roundStats := p.processSearchResults(opts, newResults, 1)
		processed = append(processed, roundProcessed...)
		mergeRoundStats(&stats, roundStats)
		updateDomainQuality(domainQualityByDomain, roundProcessed)
		stats.DomainsSeen = sortedDomainSet(domainSet)
		stats.Conflicts = detectSourceConflicts(processed)
		return RunResult{Processed: processed, Stats: stats}, nil
	}

	pendingQueries := []string{opts.Query}
	seenQueries := map[string]struct{}{}

	for round := 1; round <= opts.MaxRounds && len(pendingQueries) > 0; round++ {
		if time.Now().After(deadline) {
			debugf(opts, "time budget exhausted before round %d", round)
			break
		}

		currentQuery, remaining := popNextQuery(pendingQueries, seenQueries)
		pendingQueries = remaining
		if currentQuery == "" {
			break
		}

		resultsForRound := opts.Results
		if round > 1 {
			resultsForRound = opts.RoundResults
		}
		stats.ResultsRequested += resultsForRound
		stats.RoundsExecuted = round

		debugf(opts, "round %d query: %s", round, currentQuery)
		searchOpts := opts.SearchOptions
		searchOpts.Debug = opts.Debug
		searchOpts.Debugf = opts.Debugf
		searchResult, err := p.searchClient.SearchWithResult(currentQuery, resultsForRound, searchOpts)
		if err != nil {
			return RunResult{}, err
		}

		if stats.Provider == "" {
			stats.Provider = string(searchResult.Provider)
		}

		// Smart routing: synthesized providers bypass fetch+summarize.
		if searchResult.IsSynthesized() {
			synthesized := searchResult.Synthesized
			if stats.Model == "" {
				stats.Model = synthesized.Model
			}
			debugf(opts, "round %d synthesized answer from %s (%d sources)", round, synthesized.Provider, len(synthesized.Sources))
			roundProcessed := synthesizedToProcessed(synthesized, round)
			processed = append(processed, roundProcessed...)
			stats.RawResults += len(synthesized.Sources)
			for _, src := range synthesized.Sources {
				if u := strings.TrimSpace(src.URL); u != "" {
					seenURLs[u] = struct{}{}
					_, domain, ok := search.CanonicalizeURL(u)
					if ok && domain != "" {
						domainSet[domain] = struct{}{}
					}
				}
			}
			// Synthesized results don't do multi-round investigation.
			break
		}

		// URL provider path: fetch + summarize.
		rawResults := searchResult.URLResults
		stats.RawResults += len(rawResults)

		postProcessed, postStats := search.PostProcessResultsWithStats(rawResults, search.PostProcessOptions{
			IncludeSites:   opts.IncludeSites,
			ExcludeSites:   opts.ExcludeSites,
			PreferredSites: preferredSitesForMode(opts.Mode, opts.IncludeSites),
			DemoteSites:    lowYieldDomains(domainQualityByDomain),
			MaxResults:     resultsForRound,
		})
		stats.ResultsDeduped += postStats.DedupedCount
		mergeDomainSet(domainSet, postStats.DomainsSeen)
		debugf(opts, "round %d raw=%d postprocessed=%d deduped=%d filtered=%d invalid=%d",
			round,
			len(rawResults),
			len(postProcessed),
			postStats.DedupedCount,
			postStats.FilteredOut,
			postStats.InvalidCount,
		)

		newResults := uniqueByURL(postProcessed, seenURLs)
		debugf(opts, "round %d new unique results=%d", round, len(newResults))
		roundProcessed, roundStats := p.processSearchResults(opts, newResults, round)
		processed = append(processed, roundProcessed...)
		mergeRoundStats(&stats, roundStats)
		updateDomainQuality(domainQualityByDomain, roundProcessed)

		if opts.Mode == ModeInvestigate && hasSufficientCoverage(processed) {
			debugf(opts, "early stop after round %d: sufficient high-confidence coverage", round)
			break
		}

		if opts.Mode != ModeInvestigate || round >= opts.MaxRounds || time.Now().After(deadline) {
			continue
		}

		if round > 1 && lowMarginalGain(roundProcessed) {
			debugf(opts, "early stop after round %d: low marginal gain", round)
			break
		}

		followups := GenerateFollowUpQueries(opts.Query, currentQuery, roundProcessed, seenQueries, 3)
		for _, followup := range followups {
			normalized := normalizeQuery(followup)
			if normalized == "" {
				continue
			}
			if _, exists := seenQueries[normalized]; exists {
				continue
			}
			pendingQueries = append(pendingQueries, followup)
			stats.FollowupQueries = append(stats.FollowupQueries, followup)
		}
		debugf(opts, "round %d followups queued=%d", round, len(followups))
		if len(followups) == 0 {
			debugf(opts, "early stop after round %d: no follow-up queries generated", round)
			break
		}
	}

	stats.DomainsSeen = sortedDomainSet(domainSet)
	stats.Conflicts = detectSourceConflicts(processed)
	return RunResult{Processed: processed, Stats: stats}, nil
}

func (p *Pipeline) processSearchResults(opts RunOptions, results []types.SearchResult, round int) ([]types.ProcessedResult, RunStats) {
	processed := make([]types.ProcessedResult, 0, len(results))
	roundStats := RunStats{}

	for _, result := range results {
		content, err := p.fetchClient.Fetch(result.URL)
		if err != nil || strings.TrimSpace(content) == "" {
			debugf(opts, "skip fetch %s: %v", result.URL, err)
			continue
		}

		summary := types.SummaryResult{}
		if opts.NoSummarize {
			summary = types.SummaryResult{
				Answer:       strings.TrimSpace(truncateRunes(content, rawFallbackChars)),
				Status:       types.SummaryStatusAnswered,
				Confidence:   types.SummaryConfidenceLow,
				Evidence:     nil,
				FallbackUsed: false,
			}
		} else {
			modelSummary, err := p.summarizeClient.Summarize(opts.Query, content, opts.AnthropicKey)
			if err != nil {
				summary = types.SummaryResult{
					Answer:        strings.TrimSpace(truncateRunes(content, rawFallbackChars)),
					Status:        types.SummaryStatusPartial,
					Confidence:    types.SummaryConfidenceLow,
					FallbackUsed:  true,
					Uncertainties: []string{err.Error()},
				}
			} else {
				summary = modelSummary
			}
		}

		processed = append(processed, types.ProcessedResult{
			Title:            result.Title,
			URL:              result.URL,
			Answer:           strings.TrimSpace(summary.Answer),
			Status:           summary.Status,
			Confidence:       summary.Confidence,
			Evidence:         summary.Evidence,
			Uncertainties:    summary.Uncertainties,
			FallbackUsed:     summary.FallbackUsed,
			ChunksConsidered: summary.ChunksConsidered,
			ModelLatencyMs:   summary.ModelLatencyMs,
			Round:            round,
		})

		roundStats.ChunksConsidered += summary.ChunksConsidered
		roundStats.ModelLatencyMs += summary.ModelLatencyMs
		if summary.FallbackUsed {
			roundStats.FallbackUsed++
		}
	}

	return processed, roundStats
}

// synthesizedToProcessed converts a synthesized provider result into ProcessedResult entries.
// The main answer becomes one high-confidence result; additional sources are listed separately.
func synthesizedToProcessed(result *types.SynthesizedResult, round int) []types.ProcessedResult {
	if result == nil {
		return nil
	}

	title := "Web Search Result"
	primaryURL := ""
	if len(result.Sources) > 0 {
		title = result.Sources[0].Title
		primaryURL = result.Sources[0].URL
	}

	main := types.ProcessedResult{
		Title:      title,
		URL:        primaryURL,
		Answer:     strings.TrimSpace(result.Answer),
		Status:     types.SummaryStatusAnswered,
		Confidence: types.SummaryConfidenceHigh,
		Round:      round,
		Provider:   result.Provider,
	}

	out := []types.ProcessedResult{main}

	// Add remaining sources as individual entries so the consumer sees all referenced URLs.
	for i := 1; i < len(result.Sources); i++ {
		src := result.Sources[i]
		snippet := src.Snippet
		if snippet == "" {
			snippet = src.CitedText
		}
		out = append(out, types.ProcessedResult{
			Title:      src.Title,
			URL:        src.URL,
			Answer:     snippet,
			Status:     types.SummaryStatusAnswered,
			Confidence: types.SummaryConfidenceMedium,
			Round:      round,
			Provider:   result.Provider,
		})
	}

	return out
}

func buildResultsFromURLs(input []string) []types.SearchResult {
	results := make([]types.SearchResult, 0, len(input))
	for _, rawURL := range input {
		trimmed := strings.TrimSpace(rawURL)
		if trimmed == "" {
			continue
		}
		results = append(results, types.SearchResult{Title: trimmed, URL: trimmed})
	}
	return results
}

func popNextQuery(pending []string, seen map[string]struct{}) (string, []string) {
	for len(pending) > 0 {
		candidate := pending[0]
		pending = pending[1:]
		normalized := normalizeQuery(candidate)
		if normalized == "" {
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		return candidate, pending
	}
	return "", pending
}

func uniqueByURL(results []types.SearchResult, seen map[string]struct{}) []types.SearchResult {
	out := make([]types.SearchResult, 0, len(results))
	for _, result := range results {
		canonical := strings.TrimSpace(result.URL)
		if canonical == "" {
			continue
		}
		if _, exists := seen[canonical]; exists {
			continue
		}
		seen[canonical] = struct{}{}
		out = append(out, result)
	}
	return out
}

func mergeRoundStats(target *RunStats, add RunStats) {
	target.ChunksConsidered += add.ChunksConsidered
	target.ModelLatencyMs += add.ModelLatencyMs
	target.FallbackUsed += add.FallbackUsed
}

func mergeDomainSet(target map[string]struct{}, domains []string) {
	for _, domain := range domains {
		domain = strings.TrimSpace(domain)
		if domain == "" {
			continue
		}
		target[domain] = struct{}{}
	}
}

func sortedDomainSet(domains map[string]struct{}) []string {
	out := make([]string, 0, len(domains))
	for domain := range domains {
		out = append(out, domain)
	}
	sort.Strings(out)
	return out
}

func preferredSitesForMode(mode Mode, includeSites []string) []string {
	if len(includeSites) > 0 {
		return includeSites
	}
	if mode != ModeInvestigate {
		return nil
	}
	return defaultInvestigatePreferredSites
}

func updateDomainQuality(into map[string]*domainQuality, processed []types.ProcessedResult) {
	for _, item := range processed {
		_, domain, ok := search.CanonicalizeURL(item.URL)
		if !ok || strings.TrimSpace(domain) == "" {
			continue
		}
		q, exists := into[domain]
		if !exists {
			q = &domainQuality{}
			into[domain] = q
		}

		switch item.Status {
		case types.SummaryStatusAnswered:
			q.Answered++
		case types.SummaryStatusPartial:
			q.Partial++
		default:
			q.NotFound++
		}
		if item.FallbackUsed {
			q.Fallback++
		}
	}
}

func lowYieldDomains(quality map[string]*domainQuality) []string {
	if len(quality) == 0 {
		return nil
	}
	lowYield := make([]string, 0, len(quality))
	for domain, q := range quality {
		if q == nil {
			continue
		}
		total := q.Answered + q.Partial + q.NotFound
		if total < 2 {
			continue
		}
		if q.Answered == 0 && q.NotFound >= 2 {
			lowYield = append(lowYield, domain)
			continue
		}
		if q.Answered == 0 && q.Fallback >= 2 {
			lowYield = append(lowYield, domain)
			continue
		}
		if q.NotFound >= q.Answered+q.Partial+2 {
			lowYield = append(lowYield, domain)
		}
	}
	sort.Strings(lowYield)
	return lowYield
}

func hasSufficientCoverage(processed []types.ProcessedResult) bool {
	if len(processed) == 0 {
		return false
	}
	goodAnswers := 0
	domainSet := map[string]struct{}{}
	for _, item := range processed {
		if item.Status != types.SummaryStatusAnswered {
			continue
		}
		if item.Confidence == types.SummaryConfidenceLow {
			continue
		}
		if item.FallbackUsed {
			continue
		}
		goodAnswers++
		_, domain, ok := search.CanonicalizeURL(item.URL)
		if ok && strings.TrimSpace(domain) != "" {
			domainSet[domain] = struct{}{}
		}
	}
	return goodAnswers >= 3 && len(domainSet) >= 2
}

func lowMarginalGain(roundProcessed []types.ProcessedResult) bool {
	if len(roundProcessed) == 0 {
		return true
	}
	for _, item := range roundProcessed {
		if item.Status == types.SummaryStatusAnswered && item.Confidence != types.SummaryConfidenceLow && !item.FallbackUsed {
			return false
		}
		if item.Status == types.SummaryStatusPartial && item.Confidence == types.SummaryConfidenceHigh && !item.FallbackUsed {
			return false
		}
	}
	return true
}

func detectSourceConflicts(processed []types.ProcessedResult) []types.SourceConflict {
	conflicts := make([]types.SourceConflict, 0)
	for i := 0; i < len(processed); i++ {
		if processed[i].Status != types.SummaryStatusAnswered {
			continue
		}
		if processed[i].Confidence == types.SummaryConfidenceLow {
			continue
		}
		for j := i + 1; j < len(processed); j++ {
			if processed[j].Status != types.SummaryStatusAnswered {
				continue
			}
			if processed[j].Confidence == types.SummaryConfidenceLow {
				continue
			}

			reason, conflict := conflictReason(processed[i].Answer, processed[j].Answer)
			if !conflict {
				continue
			}
			conflicts = append(conflicts, types.SourceConflict{
				SourceA: processed[i].URL,
				SourceB: processed[j].URL,
				Reason:  reason,
			})
			if len(conflicts) >= 5 {
				return conflicts
			}
		}
	}
	return conflicts
}

func conflictReason(a string, b string) (string, bool) {
	pa := classifyPolarity(a)
	pb := classifyPolarity(b)
	if pa != 0 && pb != 0 && pa != pb {
		return "opposite polarity in source conclusions", true
	}

	tokensA := tokenSet(a)
	tokensB := tokenSet(b)
	if len(tokensA) == 0 || len(tokensB) == 0 {
		return "", false
	}

	inter := 0
	for token := range tokensA {
		if _, exists := tokensB[token]; exists {
			inter++
		}
	}
	union := len(tokensA) + len(tokensB) - inter
	if union == 0 {
		return "", false
	}
	jaccard := float64(inter) / float64(union)
	if jaccard < 0.08 {
		return "low lexical overlap between source conclusions", true
	}
	return "", false
}

func classifyPolarity(answer string) int {
	norm := strings.ToLower(answer)
	hasNegative := strings.Contains(norm, " not ") || strings.Contains(norm, " no ") || strings.Contains(norm, "never") || strings.Contains(norm, "cannot")
	hasPositive := strings.Contains(norm, " yes ") || strings.Contains(norm, " supported") || strings.Contains(norm, " available") || strings.Contains(norm, " can ")

	if hasNegative && !hasPositive {
		return -1
	}
	if hasPositive && !hasNegative {
		return 1
	}
	return 0
}

func tokenSet(text string) map[string]struct{} {
	rawTokens := strings.Fields(strings.ToLower(text))
	set := map[string]struct{}{}
	for _, token := range rawTokens {
		token = strings.Trim(token, ".,:;!?()[]{}\"'`")
		if len(token) < 3 {
			continue
		}
		if _, stop := researchStopWords[token]; stop {
			continue
		}
		set[token] = struct{}{}
		if len(set) >= 24 {
			break
		}
	}
	return set
}

func debugf(opts RunOptions, format string, args ...any) {
	if !opts.Debug {
		return
	}
	if opts.Debugf != nil {
		opts.Debugf(format, args...)
	}
}

func truncateRunes(s string, maxChars int) string {
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return string(runes[:maxChars])
}

var defaultInvestigatePreferredSites = []string{
	"github.com",
	"nakadi.io",
	"zalando-nakadi.github.io",
}

var researchStopWords = map[string]struct{}{
	"the": {}, "and": {}, "that": {}, "this": {}, "with": {}, "from": {}, "have": {}, "into": {}, "your": {},
	"their": {}, "there": {}, "where": {}, "which": {}, "while": {}, "about": {}, "because": {}, "would": {},
	"could": {}, "should": {}, "using": {}, "used": {}, "when": {}, "what": {}, "how": {}, "also": {},
}
