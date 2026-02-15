package search

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"webresearch-cli-go/internal/types"
)

type Provider string

const (
	ProviderAuto      Provider = "auto"
	ProviderExa       Provider = "exa"
	ProviderGoogle    Provider = "google"
	ProviderAnthropic Provider = "anthropic"
	ProviderBrave     Provider = "brave"
)

var defaultAutoProviderOrder = []Provider{
	ProviderExa,
	ProviderGoogle,
	ProviderAnthropic,
	ProviderBrave,
}

type Options struct {
	Provider     Provider
	ExaKey       string
	GoogleKey    string
	AnthropicKey string
	BraveKey     string
	Debug        bool
	Debugf       func(format string, args ...any)
}

// Result wraps the output of a search — either URL results for the pipeline, or a synthesized answer.
type Result struct {
	// Provider that produced this result.
	Provider Provider
	// For URL providers (Brave, Exa): populated with URLs to fetch+summarize.
	URLResults []types.SearchResult
	// For synthesized providers (Anthropic, Gemini): pre-synthesized answer.
	Synthesized *types.SynthesizedResult
}

// IsSynthesized returns true if this result contains a synthesized answer.
func (r Result) IsSynthesized() bool {
	return r.Synthesized != nil
}

const (
	timeoutFast        = 20 * time.Second // Brave, Exa
	timeoutSynthesized = 90 * time.Second // Anthropic, Gemini (multi-step)
)

type Client struct {
	fastClient        *http.Client
	synthesizedClient *http.Client
}

func NewClient() *Client {
	return &Client{
		fastClient:        &http.Client{Timeout: timeoutFast},
		synthesizedClient: &http.Client{Timeout: timeoutSynthesized},
	}
}

func (c *Client) httpClientFor(provider Provider) *http.Client {
	switch provider {
	case ProviderAnthropic, ProviderGoogle:
		return c.synthesizedClient
	default:
		return c.fastClient
	}
}

func ParseProvider(raw string) (Provider, error) {
	normalized := Provider(strings.ToLower(strings.TrimSpace(raw)))
	switch normalized {
	case "", ProviderAuto:
		return ProviderAuto, nil
	case ProviderExa, ProviderGoogle, ProviderAnthropic, ProviderBrave:
		return normalized, nil
	default:
		return "", fmt.Errorf("invalid --provider value %q (expected auto, exa, google, anthropic, brave)", raw)
	}
}

func (c *Client) Search(query string, count int, opts Options) ([]types.SearchResult, error) {
	result, err := c.SearchWithResult(query, count, opts)
	if err != nil {
		return nil, err
	}
	if result.IsSynthesized() {
		// Fallback: extract URLs from synthesized sources for callers that only want URLs.
		out := make([]types.SearchResult, 0, len(result.Synthesized.Sources))
		for _, src := range result.Synthesized.Sources {
			if strings.TrimSpace(src.URL) == "" {
				continue
			}
			out = append(out, types.SearchResult{Title: src.Title, URL: src.URL, Description: src.Snippet})
		}
		return out, nil
	}
	return result.URLResults, nil
}

func (c *Client) SearchWithResult(query string, count int, opts Options) (Result, error) {
	if strings.TrimSpace(query) == "" {
		return Result{}, fmt.Errorf("query cannot be empty")
	}
	if count <= 0 {
		return Result{}, fmt.Errorf("count must be greater than 0")
	}

	provider, err := ParseProvider(string(opts.Provider))
	if err != nil {
		return Result{}, err
	}
	if provider == "" {
		provider = ProviderAuto
	}

	chain := c.resolveProviderChain(provider, opts)
	if len(chain) == 0 {
		return Result{}, fmt.Errorf("no configured search providers for --provider=%s", provider)
	}

	failures := make([]string, 0, len(chain))
	for _, p := range chain {
		key := keyForProvider(p, opts)
		if strings.TrimSpace(key) == "" {
			continue
		}

		debugf(opts, "search provider %s: attempting query", p)
		result, err := c.searchWithProviderResult(p, query, count, key)
		if err != nil {
			debugf(opts, "search provider %s failed: %v", p, err)
			failures = append(failures, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		if !result.IsSynthesized() && len(result.URLResults) == 0 {
			debugf(opts, "search provider %s returned zero results", p)
			failures = append(failures, fmt.Sprintf("%s: returned no results", p))
			continue
		}

		debugf(opts, "search provider %s succeeded", p)
		return result, nil
	}

	if len(failures) == 0 {
		return Result{}, fmt.Errorf("no configured search providers for --provider=%s", provider)
	}
	return Result{}, fmt.Errorf("all configured search providers failed (%s)", strings.Join(failures, " | "))
}

func (c *Client) resolveProviderChain(provider Provider, opts Options) []Provider {
	if provider != ProviderAuto {
		if keyForProvider(provider, opts) == "" {
			return nil
		}
		return []Provider{provider}
	}

	chain := make([]Provider, 0, len(defaultAutoProviderOrder))
	for _, candidate := range defaultAutoProviderOrder {
		if strings.TrimSpace(keyForProvider(candidate, opts)) == "" {
			continue
		}
		chain = append(chain, candidate)
	}
	return chain
}

func keyForProvider(provider Provider, opts Options) string {
	switch provider {
	case ProviderExa:
		return strings.TrimSpace(opts.ExaKey)
	case ProviderGoogle:
		return strings.TrimSpace(opts.GoogleKey)
	case ProviderAnthropic:
		return strings.TrimSpace(opts.AnthropicKey)
	case ProviderBrave:
		return strings.TrimSpace(opts.BraveKey)
	default:
		return ""
	}
}

func (c *Client) searchWithProviderResult(provider Provider, query string, count int, apiKey string) (Result, error) {
	switch provider {
	case ProviderAnthropic:
		return c.searchAnthropicSynthesized(query, count, apiKey)
	case ProviderGoogle:
		return c.searchGoogleSynthesized(query, count, apiKey)
	case ProviderExa:
		results, err := c.searchExa(query, count, apiKey)
		if err != nil {
			return Result{}, err
		}
		return Result{Provider: provider, URLResults: results}, nil
	case ProviderBrave:
		results, err := c.searchBrave(query, count, apiKey)
		if err != nil {
			return Result{}, err
		}
		return Result{Provider: provider, URLResults: results}, nil
	default:
		return Result{}, fmt.Errorf("unsupported search provider %q", provider)
	}
}

func debugf(opts Options, format string, args ...any) {
	if !opts.Debug {
		return
	}
	if opts.Debugf != nil {
		opts.Debugf(format, args...)
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// doWithRetry executes an HTTP request with exponential backoff on 429 rate limits.
func doWithRetry(client *http.Client, req *http.Request, maxRetries int) (*http.Response, error) {
	backoff := time.Second
	var lastErr error
	for attempt := 1; attempt <= maxRetries; attempt++ {
		// Clone the request for retries (body may have been consumed).
		retryReq := req.Clone(req.Context())
		if req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			retryReq.Body = body
		}
		resp, err := client.Do(retryReq)
		if err != nil {
			lastErr = err
			if attempt < maxRetries {
				time.Sleep(backoff)
				backoff *= 2
				continue
			}
			return nil, lastErr
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			resp.Body.Close()
			lastErr = fmt.Errorf("rate limited (429)")
			if attempt < maxRetries {
				time.Sleep(backoff)
				backoff *= 2
				continue
			}
			return nil, fmt.Errorf("rate limit hit after %d retries", maxRetries)
		}
		return resp, nil
	}
	return nil, lastErr
}
