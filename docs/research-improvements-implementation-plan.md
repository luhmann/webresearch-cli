# Implementation Plan — Research UX + Secure Summarization

## Status

- Phase 0 implemented
- Phase 1 implemented
- Phase 2 implemented
- Phase 3 implemented
- Security fixture tests implemented
- End-to-end mocked integration tests implemented

## Objectives

1. Reduce repeat manual searches required by users.
2. Improve answer quality via better retrieval and source diversity.
3. Strengthen security posture with grounded, validated summarization.
4. Keep behavior predictable with clear fallbacks.

## Delivery strategy

Ship in small, reviewable phases. Each phase should be releasable.

---

## Phase 0 (already applied)

### Scope

- Update summarizer prompt to remove hard quote-length rule while keeping
  anti-injection and paraphrase-first behavior.

### Files

- `internal/summarize/summarize.go`

### Success criteria

- Prompt no longer enforces strict 125-char quote cap.
- Prompt still explicitly rejects in-page instructions.

---

## Phase 1 — Retrieval ergonomics and relevance

### Scope

- Change default `--results` from 3 to 8.
- Add `--site`, `--exclude-site`, and `--url` flags.
- Add URL canonicalization + dedupe.
- Add light domain-diversity reranking.

### Proposed file changes

- `cmd/webresearch/main.go`
  - parse new flags and pass controls to search pipeline
- `internal/search/search.go`
  - apply include/exclude filters after Brave response
- `internal/search/rank.go` (new)
  - canonicalization, dedupe, diversity rerank helpers
- `internal/types/types.go`
  - optional metadata structs for diagnostics

### Rollout notes

- Keep current output format stable by default.
- In ties, preserve original Brave ordering for predictability.

### Success criteria

- Fewer duplicate domains in top results.
- Meaningful results returned with one run for common doc queries.

---

## Phase 2 — Grounded summarization pipeline

### Scope

- Add deterministic chunking + lexical chunk ranking.
- Change model response to structured JSON-like schema.
- Validate evidence references after model response.
- Add resilient fallback when validation fails.

### Proposed file changes

- `internal/summarize/chunk.go` (new)
  - chunking, token overlap scoring, top-K selection
- `internal/summarize/prompt.go` (new)
  - prompt builders and output schema instructions
- `internal/summarize/validate.go` (new)
  - evidence and schema validation
- `internal/summarize/summarize.go`
  - orchestrate chunk -> prompt -> parse -> validate -> fallback
- `internal/types/types.go`
  - add structured summarization result types
- `cmd/webresearch/main.go`
  - render structured result in plain and JSON modes

### Security design choices

- Treat all fetched content as untrusted data.
- Never let page text alter role/instructions.
- Only accept evidence-backed answers.
- Mark fallback usage explicitly in output metadata.

### Success criteria

- Every accepted answer has validated evidence references.
- Malformed/untrusted model output falls back safely.

---

## Phase 3 — Investigate mode

### Scope

- Add multi-round research mode to reduce user retries.
- Add budgeted follow-up query generation from unresolved questions.
- Merge and rerank results across rounds.

### Proposed file changes

- `internal/research/pipeline.go` (new)
  - round orchestration and budget handling
- `internal/research/followups.go` (new)
  - unresolved-aspect extraction and follow-up query generation
- `cmd/webresearch/main.go`
  - `--mode investigate`, round controls

### Success criteria

- One command covers broad + focused retrieval for complex topics.
- Reduced need for manual iterative prompting.

---

## Testing plan

## Unit tests

- `internal/search/rank_test.go`
  - canonicalization, dedupe, domain diversity
- `internal/summarize/chunk_test.go`
  - chunk boundaries, ranking behavior
- `internal/summarize/validate_test.go`
  - evidence verification and schema checks

## Integration tests

- `cmd/webresearch/main_test.go`
  - flag parsing, error handling, fallback paths
- mocked Brave + Anthropic transport for deterministic outputs

## Security tests

- malicious content fixtures with prompt-injection patterns
- ensure no instruction-following behavior leaks into output

---

## Metrics to track per release

- `results_processed / results_requested`
- duplicate-domain rate in final top-N
- summarization fallback rate
- validation failure rate
- median total runtime

---

## Risks and mitigations

- **Risk:** stricter validation may increase fallback frequency.
  - **Mitigation:** improve chunk selection quality before tightening rules.
- **Risk:** more results increases runtime/cost.
  - **Mitigation:** parallelize fetch/summarize and add per-run time budget.
- **Risk:** new flags add CLI complexity.
  - **Mitigation:** keep defaults sensible and document examples in README.

---

## Suggested execution order

1. Phase 1 (ergonomics + retrieval quality)
2. Phase 2 (grounded summarization)
3. Phase 3 (investigate mode)

This order gives immediate UX wins first, then strengthens trust and
security without blocking short-term improvements.
