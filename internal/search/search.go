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

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 20 * time.Second},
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
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("query cannot be empty")
	}
	if count <= 0 {
		return nil, fmt.Errorf("count must be greater than 0")
	}

	provider, err := ParseProvider(string(opts.Provider))
	if err != nil {
		return nil, err
	}
	if provider == "" {
		provider = ProviderAuto
	}

	chain := c.resolveProviderChain(provider, opts)
	if len(chain) == 0 {
		return nil, fmt.Errorf("no configured search providers for --provider=%s", provider)
	}

	failures := make([]string, 0, len(chain))
	for _, p := range chain {
		key := keyForProvider(p, opts)
		if strings.TrimSpace(key) == "" {
			continue
		}

		debugf(opts, "search provider %s: attempting query", p)
		results, err := c.searchWithProvider(p, query, count, key)
		if err != nil {
			debugf(opts, "search provider %s failed: %v", p, err)
			failures = append(failures, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		if len(results) == 0 {
			debugf(opts, "search provider %s returned zero results", p)
			failures = append(failures, fmt.Sprintf("%s: returned no results", p))
			continue
		}

		debugf(opts, "search provider %s succeeded with %d results", p, len(results))
		return results, nil
	}

	if len(failures) == 0 {
		return nil, fmt.Errorf("no configured search providers for --provider=%s", provider)
	}
	return nil, fmt.Errorf("all configured search providers failed (%s)", strings.Join(failures, " | "))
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

func (c *Client) searchWithProvider(provider Provider, query string, count int, apiKey string) ([]types.SearchResult, error) {
	switch provider {
	case ProviderExa:
		return c.searchExa(query, count, apiKey)
	case ProviderGoogle:
		return c.searchGoogle(query, count, apiKey)
	case ProviderAnthropic:
		return c.searchAnthropic(query, count, apiKey)
	case ProviderBrave:
		return c.searchBrave(query, count, apiKey)
	default:
		return nil, fmt.Errorf("unsupported search provider %q", provider)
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
