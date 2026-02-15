package search

import "testing"

func TestParseProvider(t *testing.T) {
	tests := []struct {
		input   string
		want    Provider
		wantErr bool
	}{
		{input: "", want: ProviderAuto},
		{input: "auto", want: ProviderAuto},
		{input: "exa", want: ProviderExa},
		{input: "google", want: ProviderGoogle},
		{input: "anthropic", want: ProviderAnthropic},
		{input: "brave", want: ProviderBrave},
		{input: "invalid", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseProvider(tc.input)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("expected error for %q", tc.input)
			}
			continue
		}
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", tc.input, err)
		}
		if got != tc.want {
			t.Fatalf("unexpected provider for %q: got %q want %q", tc.input, got, tc.want)
		}
	}
}

func TestResolveProviderChainAutoHonorsConfiguredOrder(t *testing.T) {
	client := NewClient()
	chain := client.resolveProviderChain(ProviderAuto, Options{
		GoogleKey: "google",
		BraveKey:  "brave",
		ExaKey:    "exa",
	})

	if len(chain) != 3 {
		t.Fatalf("expected 3 providers, got %d", len(chain))
	}
	if chain[0] != ProviderExa || chain[1] != ProviderGoogle || chain[2] != ProviderBrave {
		t.Fatalf("unexpected provider order: %v", chain)
	}
}

func TestResolveProviderChainExplicitRequiresKey(t *testing.T) {
	client := NewClient()
	chain := client.resolveProviderChain(ProviderAnthropic, Options{})
	if len(chain) != 0 {
		t.Fatalf("expected no chain when key is missing, got %v", chain)
	}

	chain = client.resolveProviderChain(ProviderAnthropic, Options{AnthropicKey: "key"})
	if len(chain) != 1 || chain[0] != ProviderAnthropic {
		t.Fatalf("expected anthropic chain, got %v", chain)
	}
}

func TestSearchReturnsErrorWhenNoProviderConfigured(t *testing.T) {
	client := NewClient()
	_, err := client.Search("nakadi", 3, Options{Provider: ProviderAuto})
	if err == nil {
		t.Fatalf("expected error when no provider credentials are configured")
	}
}
