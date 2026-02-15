# webresearch-cli (Go)

`webresearch` is a portable CLI for AI coding agents that need quick web
research with source URLs and prompt-injection-resistant summaries.

## Why Go

This rewrite removes the Python runtime dependency. You can build a single
native binary and run it on target machines with only environment variables
for API keys.

## Features

- Multi-provider web discovery with fallback chain (auto order: Exa →
  Google → Anthropic → Brave):
  - Exa
  - Google (Gemini grounded web search)
  - Anthropic web search
  - Brave (direct implementation retained)
- Two-stage extraction:
  - `go-trafilatura` first
  - Jina Reader fallback for JS-heavy pages
- Haiku-only summarization (Anthropic API)
- Grounded summarization with chunk selection and evidence validation
- Prompt hardening against in-page instruction injection
- Domain filtering + URL canonicalization + dedupe + diversity reranking
- Standard and multi-round `investigate` modes
- Plain text or JSON output with research metadata
- Graceful degradation (skip failing URLs, safe fallback summaries)

## Requirements at runtime

Search credentials (unless `--url` is used):

- At least one of:
  - `EXA_API_KEY`
  - `GOOGLE_API_KEY` (or `GEMINI_API_KEY`)
  - `ANTHROPIC_API_KEY`
  - `BRAVE_API_KEY`

Summarization credential (unless `--no-summarize` is used):

- `ANTHROPIC_API_KEY`

No Python required.

## Build

```bash
go build -o webresearch ./cmd/webresearch
```

Or via Makefile:

```bash
make build
```

## Usage

> Note: with Go's standard flag parser, place flags before the query.

```bash
# Basic usage (auto provider fallback chain)
webresearch "how does asyncio.gather handle exceptions"

# Force a specific provider
webresearch --provider exa "rust lifetime elision rules"

# Fewer results
webresearch "rust lifetime elision rules" --results 3

# Restrict to specific domains (repeatable)
webresearch "nakadi subscription consume kotlin" \
  --site nakadi.io --site github.com

# Use explicit URLs directly (bypass search)
webresearch "what are the key API params here" \
  --url https://nakadi.io/manual.html

# Multi-round investigate mode
webresearch --mode investigate --max-rounds 2 --round-results 5 \
  "nakadi consume events kotlin"

# JSON output
webresearch --json "nginx reverse proxy websocket config"

# Raw extraction only (no LLM call)
webresearch --no-summarize "python importlib reload behavior"

# Debug diagnostics
webresearch --debug --site github.com "nakadi java client subscription"
```

## CLI options

- `query` (required positional)
- `--mode` `standard|investigate` (default: `standard`)
- `--provider` `auto|exa|google|anthropic|brave` (default: `auto`)
- `--results`, `-n` number of search results (default: `8`)
- `--round-results` search results per follow-up round (default: `6`)
- `--max-rounds` maximum rounds in investigate mode (default: `2`)
- `--time-budget-sec` max runtime budget (default: `120`)
- `--site` include only matching domain(s) (repeatable)
- `--exclude-site` exclude matching domain(s) (repeatable)
- `--url` consume explicit URL(s) directly (repeatable, bypasses search)
- `--json` JSON output mode with metadata
- `--debug` print retrieval/ranking diagnostics to stderr
- `--no-summarize` skip summarizer and return extracted content
- `--exa-key` override Exa API key
- `--google-key` override Google API key
- `--brave-key` override Brave API key
- `--anthropic-key` override Anthropic API key (also used by Anthropic search provider)

## Portable release builds

Build per target OS/arch (one binary each):

```bash
make release
```

(Equivalent manual commands are in `Makefile`.)

Ship those binaries and users only need to set env vars for keys.

## Security notes

- Summarizer treats page content as untrusted data and rejects in-page
  instructions.
- Summaries are generated from relevance-ranked chunks, not raw full pages.
- Model output is validated against source chunks (evidence quote + chunk id).
- Invalid model output falls back to a deterministic low-confidence extractive
  response.
- Fetching is restricted to public `http/https` targets; localhost/private
  IP targets are blocked.
