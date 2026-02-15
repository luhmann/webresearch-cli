# Research UX and Quality Improvements — Task Backlog

## Context

This backlog captures improvements to make `webresearch` feel more
frictionless while preserving security controls around model-based
summarization.

## Done now

- [x] Remove the hard 125-character quote cap from the summarization
      prompt (`internal/summarize/summarize.go`).
- [x] Keep anti-injection behavior and bias toward paraphrasing.
- [x] Keep quote usage allowed, but only when short and necessary.

## P0 — High impact, low-to-medium effort

- [x] Increase default retrieval breadth (`--results`) from `3` to `8`.
- [x] Add domain include filters: `--site <domain>` (repeatable).
- [x] Add domain exclude filters: `--exclude-site <domain>` (repeatable).
- [x] Add URL-direct mode: `--url <url>` (repeatable), bypassing search.
- [x] Add URL canonicalization + dedupe before fetch/summarize.
- [x] Add light domain-diversity reranking for top N results.

## P1 — Summarization safety + evidence quality

- [x] Add deterministic chunking of extracted page content.
- [x] Rank chunks by lexical relevance to the query (non-LLM).
- [x] Send only top-K chunks (plus optional neighboring context) to model.
- [x] Require structured summarizer output format:
      - `answer`
      - `status` (`answered|partial|not_found`)
      - `confidence` (`low|medium|high`)
      - `evidence[]` (quote + chunk id)
      - `uncertainties[]`
- [x] Validate evidence post-response:
      - quoted text exists verbatim in selected chunks
      - chunk references are valid
      - malformed outputs are rejected/fallback applied
- [x] Add suspicious-instruction detector for content chunks and mark
      those chunks in prompt context.

## P2 — Investigation workflow

- [x] Add `--mode investigate` multi-round workflow.
- [x] Add follow-up query generation from unresolved aspects.
- [x] Add configurable budget controls:
      - `--max-rounds`
      - `--round-results`
      - `--time-budget-sec`
- [x] Add result merge/dedupe across rounds with provenance tracking.

## P3 — Observability and diagnostics

- [x] Expand JSON output metadata with:
      - `domains_seen`
      - `results_deduped`
      - `chunks_considered`
      - `fallback_used`
      - `model_latency_ms`
- [x] Add `--debug` mode showing retrieval + ranking decisions.
- [x] Add explicit source conflict markers in final synthesis.

## Test backlog

- [x] Unit tests for URL canonicalization + dedupe.
- [x] Unit tests for domain-diversity reranking.
- [x] Unit tests for chunking + lexical scoring.
- [x] Unit tests for evidence validation logic.
- [x] Injection-resilience tests with malicious page fixtures.
- [x] End-to-end tests with mocked Brave + Anthropic responses.

## Non-goals (for now)

- Full semantic reranking with embeddings/vector DB.
- Browser rendering for JS pages beyond current Jina fallback.
- Multi-provider LLM orchestration.
