# gograph

[![CI](https://github.com/DmitriyVlasenko/GoGraph/actions/workflows/ci.yml/badge.svg)](https://github.com/DmitriyVlasenko/GoGraph/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/DmitriyVlasenko/GoGraph)](https://github.com/DmitriyVlasenko/GoGraph/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Compiler-accurate Go code intelligence for AI coding agents — over MCP, with 14× fewer tokens and zero guesswork.**

Coding agents burn tens of thousands of tokens running `grep` and reading whole files just to answer basic structural questions in Go — and still miss implicit interface satisfaction, pointer vs. value method sets, embedded structs, generics, and dynamic dispatch.

`gograph` indexes a Go module with the **actual Go type checker** (`go/packages`, `go/types`, SSA + VTA) and serves compact, token-budgeted answers over the **Model Context Protocol (MCP)**. It ships as a single static pure-Go binary (`CGO_ENABLED=0`) with zero external databases, zero LLM extraction cost, and a built-in Architecture/3D viewer featuring a live **Agent Lens**.

| Metric | Measured Result |
| --- | --- |
| **Live Agent Token Reduction (Grok 4.7 A/B)** | **14.0× fewer tokens (−92.9%)** — 170,461 → 12,168 tool-output tokens (6/6 exact) |
| **1st-Call Completeness & Efficiency** | **206× fewer tokens (−99.5%)** — 826 tokens total, **100% complete on call #1 in 6/6 tasks** |
| **Tool Calls per Task** | **2.6× fewer** (120 baseline calls → 46 graph calls) |
| **MCP Schema Overhead** | **~1,058 tokens** for all tools + instructions combined (prompt-cached after turn 1) |
| **Indexing Speed (`golang.org/x/tools`, ~220k LOC)** | **2.3 s warm** (incl. SSA/VTA), **12.5 ms** snapshot load, **4.4 MB** on disk |

---

## Why Agents Need a Compiler-Backed MCP Server

| Capability | `Grep` + `Read` | Tree-sitter / LLM Graph Tools | **`gograph` (`go/types` + SSA/VTA)** |
| --- | --- | --- | --- |
| Implicit interface implementations (`implements`) | Cannot prove; scans dozens of files | Heuristic name matching; misses embedding & `*T` | **Exact** — pointer/value receivers, embedding, generics, `*_test` |
| Dynamic calls (interfaces & func values) | Blind or noisy text matches | Untyped guesses | **SSA + VTA data-flow** (`[dyn]`), clearly separated from proven facts |
| Change blast radius (`impact`, incl. `git diff`) | Manual multi-hop chase across files | Approximate call graph | **Exact** direct/transitive users, affected packages & runnable tests |
| Token discipline | Full file slices flood context window | Verbose JSON payloads | **Compact text**, paged, hard token budgets per tool |
| Setup & runtime | Built-in | Native libs / Python / vector DB / LLM pass | **Single static Go binary**, auto-reindexes on file changes |

`gograph` never presents a guess as a fact. Edges proven by `go/types` are unmarked; data-flow-resolved dynamic calls carry `[dyn]`, unresolved interface dispatches carry `[iface]`, and non-call func references carry `[ref]`.

---

## Proven Efficiency: Live Agent A/B Benchmark

We ran **6 paired, isolated A/B trials (12 runs total)** on **Grok 4.7** across `testdata/fixture`, `golang.org/x/mod@v0.44.0`, and `golang.org/x/tools@v0.54.0` (335 packages, ~220k LOC). Both arms received identical prompts and strict JSON answer keys; all tool outputs were counted with `o200k_base`.

![Live A/B Token Comparison](docs/ab-benchmark/tokens-comparison.png)

| Task | Baseline (`Read`+`Grep`+`Glob`) | `gograph` (Actual Run) | `gograph` 1st Call (Complete) | Actual Saving | 1st-Call Saving |
| --- | ---: | ---: | ---: | ---: | ---: |
| `fixture`: `trace cmd/demo.smaller` | 15 calls · 3,443 tok | 4 calls · 330 tok | **48 tok** | **10.4×** | **72×** |
| `x/mod`: `implements modfile.Expr` | 17 calls · 20,813 tok | 13 calls · 1,819 tok | **99 tok** | **11.4×** | **210×** |
| `x/tools`: `impact vta.CallGraph` | 22 calls · 19,786 tok | 8 calls · 5,318 tok | **167 tok** | **3.7×** | **118×** |
| `x/tools`: `implements analysis.Fact` | 32 calls · 58,696 tok | 8 calls · 2,406 tok | **362 tok** | **24.4×** | **162×** |
| `x/mod`: `impact semver.Prerelease` | 22 calls · 20,945 tok | 6 calls · 1,359 tok | **71 tok** | **15.4×** | **295×** |
| `x/tools`: `trace ssa.WriteFunction` | 12 calls · 46,778 tok | 7 calls · 936 tok | **79 tok** | **50.0×** | **592×** |
| **Total (6/6 exact on both arms)** | **120 calls · 170,461 tok** | **46 calls · 12,168 tok** | **826 tok (6/6)** | **14.0× (−92.9%)** | **206× (−99.5%)** |

### The Strategic Insight: Unlocking Fast & Small Models

![Self-Verification Tax](docs/ab-benchmark/verification-tax.png)

In **6 out of 6 tasks**, the very first `gograph` call already returned the complete, compiler-verified answer (**826 tokens total**). Grok 4.7 spent **93.2% of its graph-arm budget (40 extra calls)** skeptically double-checking the tool with `Grep`/`Read`/`symbol` — which led us to state answer completeness explicitly in the MCP server instructions.

This also creates a disproportionate multiplier for **smaller, faster, or local models** (Flash / Mini / Haiku / 7B–32B):
- Without `gograph`, multi-hop Go reasoning (`implements`, `impact`, dynamic `trace`) requires 12–32 coordinated search/read steps and 20k–59k tokens per question, where smaller models either exhaust context or miss pointer receivers, embedded types, and `*_test` packages.
- With `gograph`, the Go compiler does 100% of the structural reasoning deterministically in milliseconds — giving smaller models frontier-grade accuracy for **~100 tokens per query**.

**Honest boundaries:** in a separate 20-question scripted benchmark (**5,966** grep/read tokens vs. **2,608** graph tokens, **−56.3%**), `gograph` won **12/12** structural queries (callers, implementations, impact), while anchored `grep` remained cheaper on **8/8** simple definition-location and exported-name lookups. Use `gograph` for structure and `grep` for raw text. Full A/B report and raw data: [`docs/ab-benchmark/README.md`](docs/ab-benchmark/README.md).

---

## What an Agent Gets in One MCP Call

Instead of grepping across packages and reading 15 files, an agent makes one compact call:

**`implements` (`{"name":"store.Repository"}` — ~45 tokens):**
```text
interface store.Repository  store/store.go:11: 3 implementations
  *store/cached.Cached  store/cached/cached.go:13
  *store/memory.Memory  store/memory/memory.go:13
  *orders.fakeRepo  orders/orders_test.go:12 [test]
```

**`impact` (`{"names":["store.Repository.Save"]}` — ~80 tokens):**
```text
impact of store.Repository.Save (depth 3)
direct (3): orders.(*Service).PlaceOrder, store/cached.(*Cached).Save, store/memory.(*Memory).Save
transitive (2): httpapi.(*Server).handlePlaceOrder, httpapi.NewServer
packages: httpapi, orders, store/cached, store/memory
tests to run (1): orders.TestPlaceOrder
test helpers (1): orders.(*fakeRepo).Save
```

### MCP Tool Surface

Every tool returns compact, line-oriented ASCII text with strict token budgets and auto-reindexes before answering when files change.

| Tool | Purpose |
| --- | --- |
| `overview` | Module map: packages, entry points, top hubs, key interfaces (call first in an unfamiliar repo) |
| `search` | Find Go declarations by exact name, prefix, camelCase initials, or substring |
| `symbol` | One declaration card: signature, doc, location, members, implements, usage counts (`source=true` adds code) |
| `trace` | Call tree (`in` callers / `out` callees), resolving dynamic `[dyn]`, `[iface]` and func-value `[ref]` steps |
| `implements` | Exact interface ↔ concrete type satisfaction (`T` and `*T`, incl. embedded and `*_test` types) |
| `refs` | Every call and reference to a symbol, tests included, grouped by file with source lines |
| `package` | A package's exported API, imports and importers without reading its files |
| `impact` | Blast radius of symbols **or a live git diff** (`diff=HEAD` / `diff=main`): affected code, packages, and tests to run |
| `reindex` | Force an immediate graph rebuild (normally automatic on file edits) |
| `architecture_snapshot` | *(With `--viz`)* Captures the current Architecture board or a specific HTTP route flow with numbered source evidence |

---

## Quick Start

### 1. Install `gograph`

Download a prebuilt static binary for Linux, macOS, or Windows (`amd64` / `arm64`) from [GitHub Releases](https://github.com/DmitriyVlasenko/GoGraph/releases), or install with Go:

```sh
go install github.com/DmitriyVlasenko/GoGraph/cmd/gograph@latest
```

Make sure `$(go env GOPATH)/bin` is on your `PATH`. Or build from source:

```sh
git clone https://github.com/DmitriyVlasenko/GoGraph.git
cd GoGraph
go build -o gograph ./cmd/gograph
go test ./...
```

### 2. Connect to Claude Code, Cursor, Codex, or any MCP client

**Claude Code** — either add it per project from your Go repo directory:

```sh
gograph install          # or: gograph install ./backend
```

This adds `gograph` to `./.mcp.json` while preserving existing MCP servers, prints a generic stdio config for other MCP clients, and prints a 4-line snippet for `CLAUDE.md` / `AGENTS.md`. Restart your client and approve the server.

Or install the **Claude Code plugin** directly from this repository's marketplace:

```sh
claude plugin marketplace add DmitriyVlasenko/GoGraph
claude plugin install gograph@gograph
```

**Cursor** (`.cursor/mcp.json`) or any other stdio MCP client:

```json
{
  "mcpServers": {
    "gograph": {
      "command": "gograph",
      "args": ["mcp", "."]
    }
  }
}
```

**OpenAI Codex CLI & ChatGPT Desktop** (`~/.codex/config.toml` or project `.codex/config.toml`):

```sh
codex mcp add gograph -- gograph mcp .
```

Or add directly to `config.toml`:

```toml
[mcp_servers.gograph]
command = "gograph"
args = ["mcp", "."]
```

### 3. Try any MCP tool from the CLI

```sh
go run ./cmd/gograph call -C examples/bookshop implements '{"name":"store.Repository"}'
go run ./cmd/gograph call -C examples/bookshop trace '{"name":"PlaceOrder","depth":3}'
go run ./cmd/gograph call -C examples/bookshop impact '{"diff":"HEAD"}'
```

---

## Live Human Visibility: Agent Lens, Architecture Board & Mermaid Export

While `gograph` is built for AI agents first, it also gives engineers real-time visibility into both the codebase and what the agent is touching — powered by a dependency-free `go:embed` WebGL + Architecture UI (loopback-only, zero CDN requests).

### Agent Lens (`mcp --viz`)

Run the MCP server and viewer in one process sharing a single live index:

```sh
gograph mcp --viz 127.0.0.1:7780 .
```

Open `http://127.0.0.1:7780/` while your agent works. Every MCP tool call lights up the queried packages/symbols in amber in real time, with a live call feed and running token counter. If the port is taken, MCP tools still work without interruption.

### Interactive Architecture Board & 3D Graph

`gograph` derives **Overview**, **Services** (PostgreSQL, Redis, Kafka, gRPC, HTTP, Prometheus, slog, object storage, search, jobs), **Request Flow**, and **Detailed** views directly from typed source evidence:

![Checkout Services Architecture Board](docs/m38/services1366.png)

Run any standalone demo without an AI client:

```sh
go run ./cmd/gograph serve --addr 127.0.0.1:7885 examples/checkout   # Services + Request Flow (API, worker, PG, Kafka, Redis)
go run ./cmd/gograph serve --addr 127.0.0.1:7782 examples/login      # Multi-program HTTP client → route matching
go run ./internal/devtools/lensdemo -addr 127.0.0.1:7781 -gap 3s examples/bookshop  # Scripted Agent Lens demo
```

Controls: drag cards to rearrange, drag background to pan, scroll to zoom, `/` to search, `F` to fit, `Escape` to step back.

### Export a Diagram (`gograph diagram`)

Print any Architecture view (`overview`, `flow`, `services`, `detailed`) as GitHub-ready Mermaid in Markdown, with source-location comments and explicit proof vs. possible legends (`--possible`, `--raw`):

```sh
go run ./cmd/gograph diagram --view services examples/checkout
go run ./cmd/gograph diagram --view flow --route "POST /orders" examples/bookshop
go run ./cmd/gograph diagram --view detailed --service example.com/bookshop/cmd/bookshop.main examples/bookshop
```

Output of the first command on `examples/checkout`:

```mermaid
---
config:
  theme: base
  themeVariables:
    edgeLabelBackground: "#1e293b"
    lineColor: "#64748b"
    textColor: "#e2e8f0"
---
flowchart LR
  %% cmd/api/main.go:21 (+3)
  n0[["cmd/api<br/>2 HTTP routes"]]
  %% cmd/api/main.go:29 (+3)
  n1[/"Kafka<br/>consume · publish"/]
  %% cmd/api/main.go:27 (+3)
  n2[("Redis<br/>read · write")]
  %% cmd/worker/main.go:14
  n3[["cmd/worker<br/>Executable"]]
  %% cmd/api/main.go:22 (+1)
  n4[("PostgreSQL<br/>query")]
  %% cmd/api/main.go:40
  n0 -->|"#160;query#160;"| n4
  %% cmd/api/main.go:44
  n0 -->|"#160;publish#160;"| n1
  %% cmd/api/main.go:53
  n0 -->|"#160;read#160;"| n2
  %% cmd/worker/main.go:26
  n3 -->|"#160;consume#160;"| n1
  %% cmd/worker/main.go:30
  n3 -->|"#160;write#160;"| n2
  classDef program fill:#dbeafe,stroke:#2563eb,color:#1e3a8a,stroke-width:1.5px
  class n0,n3 program
  classDef store fill:#fef3c7,stroke:#d97706,color:#78350f,stroke-width:1.5px
  class n2,n4 store
  classDef queue fill:#fce7f3,stroke:#db2777,color:#831843,stroke-width:1.5px
  class n1 queue
  linkStyle default stroke:#64748b,stroke-width:1.5px,color:#e2e8f0,font-size:12px
```

Generated by `gograph diagram --view services` from example.com/checkout. Every arrow is proven by the Go type checker. A technology box groups every client of that technology; it does not show that they share one instance.

---

## Performance & Footprint

Measured on Windows amd64, Go 1.27, `CGO_ENABLED=0` (pure Go, single binary, no external services):

| Module | Go LOC | Packages | Symbols | Edges | Warm Index (with SSA/VTA) | Snapshot Size | Snapshot Load |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `gograph` (this repo) | ~15k | 13 | 1,244 | 12,839 | **0.43 s** | **437 KB** | — |
| `golang.org/x/tools` v0.54.0 | ~220k | 335 | 11,289 | 121,760 | **2.3 s** *(1.55 s static)* | **4.4 MB** | **12.5 ms** |

> Status: active early development. All core MCP tools, SSA/VTA dynamic call resolution, `impact diff`, Architecture/Services views, Agent Lens, and Mermaid export are built and golden-tested.
