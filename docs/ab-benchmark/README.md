# Live Agent A/B Benchmark (Grok 4.7)

> Measured on 2026-12-13 across 6 paired isolated trials (12 runs total) on `testdata/fixture`, `golang.org/x/mod@v0.44.0`, and `golang.org/x/tools@v0.54.0` (335 packages).

## Headline Results

Both arms achieved **6/6 exact matches** against the strict JSON answer key in `internal/devtools/bench/cases.py`.

- **Baseline (`Read` + `Grep` + `Glob`):** **170,461** tool-output tokens across **120** tool calls (49 turns).
- **Graph (`gograph`, actual Grok 4.7 run):** **12,168** tool-output tokens across **46** tool calls (42 turns) — **14.0× fewer tokens (−92.9%)** and **2.6× fewer tool calls**.
- **Graph (1st call alone — already 100% complete in 6/6 tasks):** **826** tool-output tokens across **6** tool calls — **206× fewer tokens (−99.5%)**.

![Live A/B Token Comparison](tokens-comparison.png)

## The Core Finding: 826 Tokens vs. 12,168 Tokens (The Self-Verification Tax)

The most important product insight from running a real agent (rather than hand-written scripts) was **how Grok 4.7 behaved after receiving the exact answer on call #1**:

1. In **every single one of the 6 tasks**, Grok 4.7 picked the right `gograph` tool immediately (`trace`, `implements`, or `impact`) and received the **100% complete, compiler-verified answer** in **48–362 tokens** (**826 tokens total across all 6 tasks**).
2. Despite already having the exact answer, Grok 4.7 spent **40 additional tool calls** and **11,342 extra tokens (93.2% of its Graph-arm budget)** double-checking the graph:
   - `mod_implements` (`modfile.Expr`): call #1 returned all 6 `*T` implementers in **99 tokens**. The agent then made **12 extra calls** (`symbol source=true` on all 6 structs + `Comments` + `Expr`, plus `search Span`, `search Comment`, `overview`) to verify the `*` pointer requirement and test coverage.
   - `tools_implements` (`go/analysis.Fact`): call #1 returned all 13 `*T` implementers (including external `*_test` packages) in **362 tokens**. The agent still ran `symbol`, `search AFact`, and **5 `Grep` calls** to confirm no test types were missed.
   - `tools_impact` (`go/callgraph/vta.CallGraph`): call #1 returned all 12 affected declarations (direct, transitive, tests, benchmarks) in **167 tokens**. The agent followed up with `symbol`, `trace`, `refs`, `search CallGraph` (507 matches), `Grep`, and `Read`.
   - `mod_impact` (`semver.Prerelease`): call #1 returned all 7 hits in **71 tokens**. The agent ran 5 more turns (`symbol`, `refs`, `trace`, `package semver`, `package module`).
   - `tools_trace` (`go/ssa.WriteFunction`): call #1 returned all 3 direct callers in **79 tokens**. The agent ran 6 more calls (`refs`, `symbol`, `trace depth=2`, `search`).
   - `fixture_trace` (`cmd/demo.smaller`): call #1 returned `dyn:cmd/demo.pick` and `ref:cmd/demo.smallest` in **48 tokens**. The agent tried `refs` with an invalid `tests=true` flag, then fell back to `Grep` + `Read`.

![Self-Verification Tax](verification-tax.png)

### Why This Matters Enormously for Smaller / Less-Capable Models

This asymmetry reveals a major architectural advantage for **smaller, faster, or context-constrained models** (e.g., Mini / Flash / Haiku / local 7B–32B models):

- **Without `gograph`**, answering structural Go questions (`implements`, multi-hop `impact`, `[dyn]`/`[ref]` `trace`) requires 12–32 coordinated `Grep` and `Read` steps plus tracking implicit interface satisfaction, embedded structs, pointer vs. value method sets, and external `*_test` packages across 100+ files. Weak models either burn through their entire context window (20k–59k tokens per single question!) or miss embedded/pointer/test cases and hallucinate.
- **With `gograph`**, the Go compiler (`go/types` + SSA/VTA) does 100% of that structural reasoning deterministically in milliseconds. Because smaller/less-skeptical models tend **not** to run multi-turn cross-verification loops against tool output, they take the first answer directly and pay closer to **~826 tokens instead of 170,461** — preserving almost their entire context window while getting compiler-accurate answers they could not reliably derive with `grep + read`.
- **For frontier models** (like Grok 4.7), the payoff is already **14×**, and explicitly stating in `mcpserver.Instructions` that `implements`, `impact`, and `trace(tests=true)` are **module-complete including `*_test` packages** should eliminate most of the 93.2% self-verification overhead.

## Per-Case Breakdown

| Case | Baseline OK / Calls / Tokens | Graph OK / Calls / Actual Tokens | Graph 1st Call (Already Complete) | Actual Reduction | 1st-Call Reduction |
|---|---:|---:|---:|---:|---:|
| `fixture`: `trace cmd/demo.smaller` | OK · 15 · 3,443 | OK · 4 · 330 | 48 (`trace`) | **10.4×** | **72×** |
| `x/mod`: `implements modfile.Expr` | OK · 17 · 20,813 | OK · 13 · 1,819 | 99 (`implements`) | **11.4×** | **210×** |
| `x/tools`: `impact vta.CallGraph` | OK · 22 · 19,786 | OK · 8 · 5,318 | 167 (`impact`) | **3.7×** | **118×** |
| `x/tools`: `implements analysis.Fact` | OK · 32 · 58,696 | OK · 8 · 2,406 | 362 (`implements`) | **24.4×** | **162×** |
| `x/mod`: `impact semver.Prerelease` | OK · 22 · 20,945 | OK · 6 · 1,359 | 71 (`impact`) | **15.4×** | **295×** |
| `x/tools`: `trace ssa.WriteFunction` | OK · 12 · 46,778 | OK · 7 · 936 | 79 (`trace`) | **50.0×** | **592×** |
| **Total (6 pairs)** | **6/6 · 120 · 170,461** | **6/6 · 46 · 12,168** | **826 (6/6 complete)** | **14.0× (−92.9%)** | **206× (−99.5%)** |

## Actionable Findings for `gograph`

1. **Tell agents to trust complete answers (`internal/mcpserver/server.go`):** Update `Instructions` so the model knows `implements`, `impact`, and `trace(tests=true)` are complete across all module packages (including `*_test`) and backed by `go/types` + SSA/VTA — no need to re-check with `Grep`/`Read`/`symbol` unless the output is truncated or reports load errors.
2. **Make completeness visible in tool headers:** e.g., `implements` can note `(incl. tests)` or clarify `*T = pointer required`, removing the exact doubt that triggered 12 extra `symbol` calls on `modfile.Expr`.
3. **Minor schema friction spotted live:** On `fixture_trace`, Grok 4.7 passed `tests=true` to `refs` and hit a schema validation error because `refs` always includes tests and does not accept `tests`. Clarifying `refs` description ("all uses incl. tests") prevents wasted turns.

## Methodology & Limitations

- **Isolation:** Each target module was copied into a fresh temp directory without `EXPECTED.md`, `CLAUDE.md`, goldens, or benchmark scripts. Both arms received the exact same task prompt and strict JSON output requirement from `internal/devtools/bench/headless.py`.
- **What is measured:** Exact `o200k_base` token counts of all tool outputs returned to the agent (`Read` line slices, `rg` grep outputs, `Glob` lists, and logged `gograph call` stdout/stderr). Raw data is stored in [`results.json`](results.json).
- **What is not measured:** Full LLM prompt/reasoning/cache billing tokens (subagent runtime does not expose provider billing telemetry), index build time (pre-built once per module), and MCP tool-list schema overhead (~930 tokens/turn when served over MCP stdio vs. `gograph call`). Note that even adding `930 × 42 turns ≈ 39,060` uncached schema tokens would still be well below the baseline's 170,461 tool-output tokens alone (and in real MCP sessions, tool schemas are prompt-cached after turn 1).
- **Interactive view:** Open [`index.html`](index.html) locally in any browser (zero external requests, works over `file://`).
