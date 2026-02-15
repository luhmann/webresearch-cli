package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"webresearch-cli-go/internal/fetch"
	"webresearch-cli-go/internal/research"
	"webresearch-cli-go/internal/search"
	"webresearch-cli-go/internal/summarize"
	"webresearch-cli-go/internal/types"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("value cannot be empty")
	}
	*s = append(*s, trimmed)
	return nil
}

type jsonOutput struct {
	Query   string                  `json:"query"`
	Results []types.ProcessedResult `json:"results"`
	Meta    struct {
		ResultsRequested int                    `json:"results_requested"`
		ResultsProcessed int                    `json:"results_processed"`
		Model            string                 `json:"model"`
		DomainsSeen      []string               `json:"domains_seen,omitempty"`
		ResultsDeduped   int                    `json:"results_deduped"`
		ChunksConsidered int                    `json:"chunks_considered"`
		FallbackUsed     int                    `json:"fallback_used"`
		ModelLatencyMs   int64                  `json:"model_latency_ms"`
		RoundsExecuted   int                    `json:"rounds_executed"`
		FollowupQueries  []string               `json:"followup_queries,omitempty"`
		Conflicts        []types.SourceConflict `json:"conflicts,omitempty"`
	} `json:"meta"`
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("webresearch", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	results := fs.Int("results", 8, "Number of search results to fetch and summarize")
	fs.IntVar(results, "n", 8, "Number of search results to fetch and summarize")
	roundResults := fs.Int("round-results", 6, "Number of search results per follow-up round")
	maxRounds := fs.Int("max-rounds", 2, "Maximum research rounds in investigate mode")
	timeBudgetSec := fs.Int("time-budget-sec", 120, "Maximum runtime budget in seconds")
	mode := fs.String("mode", string(research.ModeStandard), "Research mode: standard or investigate")
	jsonMode := fs.Bool("json", false, "Output structured JSON")
	debugMode := fs.Bool("debug", false, "Print debug diagnostics to stderr")
	noSummarize := fs.Bool("no-summarize", false, "Skip summarization and return raw extracted content")
	braveKey := fs.String("brave-key", "", "Brave API key (fallback: BRAVE_API_KEY env var)")
	anthropicKey := fs.String("anthropic-key", "", "Anthropic API key (fallback: ANTHROPIC_API_KEY env var)")

	var includeSites stringSliceFlag
	var excludeSites stringSliceFlag
	var directURLs stringSliceFlag
	fs.Var(&includeSites, "site", "Restrict results to this domain (repeatable)")
	fs.Var(&excludeSites, "exclude-site", "Exclude this domain from results (repeatable)")
	fs.Var(&directURLs, "url", "Use this URL directly (repeatable, bypasses search)")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: webresearch [options] <query>\n\n")
		fmt.Fprintln(os.Stderr, "Options:")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		fmt.Fprintln(os.Stderr, "Error: query is required.")
		fs.Usage()
		return 2
	}

	selectedMode, err := parseMode(*mode)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 2
	}

	useDirectURLs := len(directURLs) > 0
	if !useDirectURLs && *results <= 0 {
		fmt.Fprintln(os.Stderr, "Error: --results must be greater than 0.")
		return 2
	}
	if *roundResults <= 0 {
		fmt.Fprintln(os.Stderr, "Error: --round-results must be greater than 0.")
		return 2
	}
	if *maxRounds <= 0 {
		fmt.Fprintln(os.Stderr, "Error: --max-rounds must be greater than 0.")
		return 2
	}
	if *timeBudgetSec <= 0 {
		fmt.Fprintln(os.Stderr, "Error: --time-budget-sec must be greater than 0.")
		return 2
	}

	finalBraveKey := strings.TrimSpace(*braveKey)
	if !useDirectURLs {
		if finalBraveKey == "" {
			finalBraveKey = strings.TrimSpace(os.Getenv("BRAVE_API_KEY"))
		}
		if finalBraveKey == "" {
			fmt.Fprintln(os.Stderr, "Error: missing Brave API key. Set BRAVE_API_KEY or use --brave-key.")
			return 2
		}
	}

	finalAnthropicKey := strings.TrimSpace(*anthropicKey)
	if !*noSummarize {
		if finalAnthropicKey == "" {
			finalAnthropicKey = strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
		}
		if finalAnthropicKey == "" {
			fmt.Fprintln(os.Stderr, "Error: missing Anthropic API key. Set ANTHROPIC_API_KEY or use --anthropic-key.")
			return 2
		}
	}

	pipeline := research.NewPipeline(search.NewClient(), fetch.NewClient(), summarize.NewClient())
	pipelineResult, err := pipeline.Run(research.RunOptions{
		Mode:          selectedMode,
		Query:         query,
		BraveKey:      finalBraveKey,
		AnthropicKey:  finalAnthropicKey,
		NoSummarize:   *noSummarize,
		Results:       *results,
		RoundResults:  *roundResults,
		MaxRounds:     *maxRounds,
		TimeBudgetSec: *timeBudgetSec,
		IncludeSites:  []string(includeSites),
		ExcludeSites:  []string(excludeSites),
		DirectURLs:    []string(directURLs),
		Debug:         *debugMode,
		Debugf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "Debug: "+format+"\n", args...)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}

	if len(pipelineResult.Processed) == 0 {
		if *jsonMode {
			payload := buildJSONOutput(query, pipelineResult)
			if err := printJSON(payload); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
		} else {
			fmt.Printf("No processable results for: %s\n\n", query)
			fmt.Printf("Summary: Searched %d results, successfully processed 0.\n", pipelineResult.Stats.ResultsRequested)
		}
		return 0
	}

	if *jsonMode {
		payload := buildJSONOutput(query, pipelineResult)
		if err := printJSON(payload); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		return 0
	}

	printPlain(query, pipelineResult)
	return 0
}

func parseMode(raw string) (research.Mode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(research.ModeStandard):
		return research.ModeStandard, nil
	case string(research.ModeInvestigate):
		return research.ModeInvestigate, nil
	default:
		return "", fmt.Errorf("invalid --mode value %q (expected standard or investigate)", raw)
	}
}

func buildJSONOutput(query string, result research.RunResult) jsonOutput {
	out := jsonOutput{
		Query:   query,
		Results: result.Processed,
	}
	out.Meta.ResultsRequested = result.Stats.ResultsRequested
	out.Meta.ResultsProcessed = len(result.Processed)
	out.Meta.Model = "haiku"
	out.Meta.DomainsSeen = result.Stats.DomainsSeen
	out.Meta.ResultsDeduped = result.Stats.ResultsDeduped
	out.Meta.ChunksConsidered = result.Stats.ChunksConsidered
	out.Meta.FallbackUsed = result.Stats.FallbackUsed
	out.Meta.ModelLatencyMs = result.Stats.ModelLatencyMs
	out.Meta.RoundsExecuted = result.Stats.RoundsExecuted
	out.Meta.FollowupQueries = result.Stats.FollowupQueries
	out.Meta.Conflicts = result.Stats.Conflicts
	return out
}

func printJSON(payload jsonOutput) error {
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode JSON output: %w", err)
	}
	fmt.Println(string(encoded))
	return nil
}

func printPlain(query string, result research.RunResult) {
	processed := result.Processed
	for i, item := range processed {
		fmt.Printf("## Result %d: [%s]\n", i+1, item.Title)
		fmt.Printf("Source: %s\n", item.URL)
		if item.Round > 0 {
			fmt.Printf("Round: %d\n", item.Round)
		}
		if item.Status != "" {
			if item.Confidence != "" {
				fmt.Printf("Status: %s (confidence: %s)\n", item.Status, item.Confidence)
			} else {
				fmt.Printf("Status: %s\n", item.Status)
			}
		}
		fmt.Printf("\n%s\n", item.Answer)

		if len(item.Uncertainties) > 0 {
			fmt.Printf("\nUncertainty: %s\n", strings.Join(item.Uncertainties, " | "))
		}
		if item.FallbackUsed {
			fmt.Printf("Note: fallback summarization used for this source.\n")
		}
		if i < len(processed)-1 {
			fmt.Print("\n---\n\n")
		}
	}

	if len(result.Stats.Conflicts) > 0 {
		fmt.Print("\n---\n\nPotential source conflicts detected:\n")
		for _, conflict := range result.Stats.Conflicts {
			fmt.Printf("- %s <> %s (%s)\n", conflict.SourceA, conflict.SourceB, conflict.Reason)
		}
	}

	fmt.Printf(
		"\n---\n\nSummary: Searched %d results, successfully processed %d.",
		result.Stats.ResultsRequested,
		len(processed),
	)
	fmt.Printf(" Rounds: %d.\n", result.Stats.RoundsExecuted)
}
