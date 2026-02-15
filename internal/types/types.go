package types

type SearchResult struct {
	Title       string
	URL         string
	Description string
}

type SummaryStatus string

const (
	SummaryStatusAnswered SummaryStatus = "answered"
	SummaryStatusPartial  SummaryStatus = "partial"
	SummaryStatusNotFound SummaryStatus = "not_found"
)

type SummaryConfidence string

const (
	SummaryConfidenceLow    SummaryConfidence = "low"
	SummaryConfidenceMedium SummaryConfidence = "medium"
	SummaryConfidenceHigh   SummaryConfidence = "high"
)

type Evidence struct {
	Quote   string `json:"quote"`
	ChunkID string `json:"chunk_id"`
}

type SummaryResult struct {
	Answer           string            `json:"answer"`
	Status           SummaryStatus     `json:"status"`
	Confidence       SummaryConfidence `json:"confidence"`
	Evidence         []Evidence        `json:"evidence,omitempty"`
	Uncertainties    []string          `json:"uncertainties,omitempty"`
	FallbackUsed     bool              `json:"fallback_used,omitempty"`
	ChunksConsidered int               `json:"chunks_considered,omitempty"`
	ModelLatencyMs   int64             `json:"model_latency_ms,omitempty"`
}

type ProcessedResult struct {
	Title            string            `json:"title"`
	URL              string            `json:"url"`
	Answer           string            `json:"answer"`
	Status           SummaryStatus     `json:"status,omitempty"`
	Confidence       SummaryConfidence `json:"confidence,omitempty"`
	Evidence         []Evidence        `json:"evidence,omitempty"`
	Uncertainties    []string          `json:"uncertainties,omitempty"`
	FallbackUsed     bool              `json:"fallback_used,omitempty"`
	ChunksConsidered int               `json:"chunks_considered,omitempty"`
	ModelLatencyMs   int64             `json:"model_latency_ms,omitempty"`
	Round            int               `json:"round,omitempty"`
	Provider         string            `json:"provider,omitempty"`
}

type SourceConflict struct {
	SourceA string `json:"source_a"`
	SourceB string `json:"source_b"`
	Reason  string `json:"reason"`
}

// SearchSource from a synthesized search provider.
type SearchSource struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Snippet   string `json:"snippet,omitempty"`
	CitedText string `json:"cited_text,omitempty"`
}

// SynthesizedResult is returned by providers that produce their own answers (Anthropic, Gemini).
type SynthesizedResult struct {
	Provider string         `json:"provider"`
	Answer   string         `json:"answer"`
	Sources  []SearchSource `json:"sources"`
	Model    string         `json:"model,omitempty"`
}
