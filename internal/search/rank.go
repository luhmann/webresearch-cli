package search

import (
	"net/url"
	"path"
	"sort"
	"strings"

	"webresearch-cli-go/internal/types"
)

type PostProcessOptions struct {
	IncludeSites   []string
	ExcludeSites   []string
	PreferredSites []string
	DemoteSites    []string
	MaxResults     int
}

type PostProcessStats struct {
	InputCount   int
	InvalidCount int
	FilteredOut  int
	DedupedCount int
	OutputCount  int
	DomainsSeen  []string
}

type normalizedResult struct {
	result types.SearchResult
	domain string
	rank   int
	score  float64
}

var trackingQueryParams = map[string]struct{}{
	"fbclid":       {},
	"gclid":        {},
	"mc_cid":       {},
	"mc_eid":       {},
	"ref":          {},
	"ref_src":      {},
	"source":       {},
	"spm":          {},
	"utm_campaign": {},
	"utm_content":  {},
	"utm_id":       {},
	"utm_medium":   {},
	"utm_name":     {},
	"utm_source":   {},
	"utm_term":     {},
	"ved":          {},
}

func PostProcessResults(results []types.SearchResult, opts PostProcessOptions) []types.SearchResult {
	processed, _ := PostProcessResultsWithStats(results, opts)
	return processed
}

func PostProcessResultsWithStats(results []types.SearchResult, opts PostProcessOptions) ([]types.SearchResult, PostProcessStats) {
	stats := PostProcessStats{InputCount: len(results)}
	if len(results) == 0 {
		return nil, stats
	}

	includeSites := normalizeDomainList(opts.IncludeSites)
	excludeSites := normalizeDomainList(opts.ExcludeSites)
	preferredSites := normalizeDomainList(opts.PreferredSites)
	demoteSites := normalizeDomainList(opts.DemoteSites)

	normalized := make([]normalizedResult, 0, len(results))
	seen := map[string]struct{}{}
	domainsSeen := map[string]struct{}{}

	for idx, item := range results {
		canonicalURL, domain, ok := canonicalizeForProcessing(item.URL)
		if !ok {
			stats.InvalidCount++
			continue
		}
		if !isDomainAllowed(domain, includeSites, excludeSites) {
			stats.FilteredOut++
			continue
		}
		if _, exists := seen[canonicalURL]; exists {
			stats.DedupedCount++
			continue
		}
		seen[canonicalURL] = struct{}{}
		domainsSeen[domain] = struct{}{}

		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = "Untitled"
		}

		normalized = append(normalized, normalizedResult{
			result: types.SearchResult{
				Title:       title,
				URL:         canonicalURL,
				Description: strings.TrimSpace(item.Description),
			},
			domain: domain,
			rank:   idx,
			score:  float64(len(results) - idx),
		})
	}

	normalized = rankByDomainPriority(normalized, preferredSites, demoteSites)
	diversified := diversifyByDomain(normalized)
	if opts.MaxResults > 0 && len(diversified) > opts.MaxResults {
		diversified = diversified[:opts.MaxResults]
	}

	final := make([]types.SearchResult, 0, len(diversified))
	for _, item := range diversified {
		final = append(final, item.result)
	}

	stats.OutputCount = len(final)
	stats.DomainsSeen = sortedDomainList(domainsSeen)
	return final, stats
}

func CanonicalizeURL(rawURL string) (string, string, bool) {
	return canonicalizeForProcessing(rawURL)
}

func canonicalizeForProcessing(rawURL string) (string, string, bool) {
	parsedURL, err := parseURLWithOptionalScheme(rawURL)
	if err != nil {
		return "", "", false
	}

	scheme := strings.ToLower(strings.TrimSpace(parsedURL.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", "", false
	}

	host := strings.ToLower(strings.TrimSpace(parsedURL.Hostname()))
	if host == "" {
		return "", "", false
	}
	normalizedHost := normalizeDomain(host)
	if normalizedHost == "" {
		return "", "", false
	}

	port := strings.TrimSpace(parsedURL.Port())
	if port != "" && !isDefaultPort(scheme, port) {
		parsedURL.Host = normalizedHost + ":" + port
	} else {
		parsedURL.Host = normalizedHost
	}
	parsedURL.Scheme = scheme
	parsedURL.Fragment = ""
	parsedURL.User = nil

	cleanPath := path.Clean(parsedURL.Path)
	if cleanPath == "." {
		cleanPath = "/"
	}
	if cleanPath != "/" {
		cleanPath = strings.TrimSuffix(cleanPath, "/")
	}
	parsedURL.Path = cleanPath
	parsedURL.RawPath = ""

	query := parsedURL.Query()
	for key := range query {
		if isTrackingQueryParam(key) {
			query.Del(key)
		}
	}
	parsedURL.RawQuery = query.Encode()

	return parsedURL.String(), normalizeDomain(normalizedHost), true
}

func parseURLWithOptionalScheme(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, url.InvalidHostError("empty URL")
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}

	if parsed.Scheme == "" && parsed.Host == "" {
		return url.Parse("https://" + trimmed)
	}
	if parsed.Scheme == "" && parsed.Host != "" {
		parsed.Scheme = "https"
	}
	return parsed, nil
}

func isDefaultPort(scheme string, port string) bool {
	return (scheme == "http" && port == "80") || (scheme == "https" && port == "443")
}

func isTrackingQueryParam(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	if strings.HasPrefix(key, "utm_") {
		return true
	}
	_, isTracking := trackingQueryParams[key]
	return isTracking
}

func normalizeDomainList(domains []string) []string {
	if len(domains) == 0 {
		return nil
	}

	normalized := make([]string, 0, len(domains))
	seen := map[string]struct{}{}
	for _, domain := range domains {
		n := normalizeDomain(domain)
		if n == "" {
			continue
		}
		if _, exists := seen[n]; exists {
			continue
		}
		seen[n] = struct{}{}
		normalized = append(normalized, n)
	}
	return normalized
}

func normalizeDomain(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return ""
	}

	withScheme := raw
	if !strings.Contains(raw, "://") {
		withScheme = "https://" + raw
	}
	if parsed, err := url.Parse(withScheme); err == nil {
		host := strings.TrimSpace(strings.ToLower(parsed.Hostname()))
		if host != "" {
			raw = host
		}
	}

	raw = strings.TrimPrefix(raw, ".")
	raw = strings.TrimSuffix(raw, ".")
	raw = strings.TrimPrefix(raw, "www.")
	return raw
}

func isDomainAllowed(domain string, includeSites []string, excludeSites []string) bool {
	if len(includeSites) > 0 {
		included := false
		for _, include := range includeSites {
			if domainMatches(domain, include) {
				included = true
				break
			}
		}
		if !included {
			return false
		}
	}

	for _, exclude := range excludeSites {
		if domainMatches(domain, exclude) {
			return false
		}
	}
	return true
}

func domainMatches(domain string, pattern string) bool {
	domain = normalizeDomain(domain)
	pattern = normalizeDomain(pattern)
	if domain == "" || pattern == "" {
		return false
	}
	if domain == pattern {
		return true
	}
	return strings.HasSuffix(domain, "."+pattern)
}

func rankByDomainPriority(results []normalizedResult, preferredSites []string, demoteSites []string) []normalizedResult {
	if len(results) <= 1 {
		return results
	}

	scored := make([]normalizedResult, len(results))
	copy(scored, results)

	for i := range scored {
		domain := scored[i].domain
		for _, preferred := range preferredSites {
			if domainMatches(domain, preferred) {
				scored[i].score += 1.75
				break
			}
		}
		for _, demoted := range demoteSites {
			if domainMatches(domain, demoted) {
				scored[i].score -= 2.25
				break
			}
		}
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score == scored[j].score {
			return scored[i].rank < scored[j].rank
		}
		return scored[i].score > scored[j].score
	})
	return scored
}

func diversifyByDomain(results []normalizedResult) []normalizedResult {
	if len(results) <= 1 {
		return results
	}

	buckets := make(map[string][]normalizedResult, len(results))
	domainOrder := make([]string, 0, len(results))

	for _, result := range results {
		domain := result.domain
		if domain == "" {
			domain = "(unknown)"
		}
		if _, exists := buckets[domain]; !exists {
			domainOrder = append(domainOrder, domain)
		}
		buckets[domain] = append(buckets[domain], result)
	}

	diversified := make([]normalizedResult, 0, len(results))
	remaining := len(results)
	for remaining > 0 {
		madeProgress := false
		for _, domain := range domainOrder {
			bucket := buckets[domain]
			if len(bucket) == 0 {
				continue
			}
			diversified = append(diversified, bucket[0])
			buckets[domain] = bucket[1:]
			remaining--
			madeProgress = true
		}
		if !madeProgress {
			break
		}
	}

	return diversified
}

func sortedDomainList(domains map[string]struct{}) []string {
	if len(domains) == 0 {
		return nil
	}
	out := make([]string, 0, len(domains))
	for domain := range domains {
		if domain == "" {
			continue
		}
		out = append(out, domain)
	}
	sort.Strings(out)
	return out
}
