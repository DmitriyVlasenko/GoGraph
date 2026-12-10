# bookshop: a small, realistic module for trying gograph

This is a ~500-line HTTP service with the shapes that make grep expensive in Go:

- a `store.Repository` interface with two implementations and a test fake;
- an order service that calls through interfaces and notifies in a goroutine;
- HTTP handlers registered on a mux as func values, and `http.Handler` middleware;
- a generic LRU cache;
- custom error types.

It is its own module, so the root module's `go test ./...` ignores it.
`internal/index.TestBuildExamples` keeps it indexing cleanly.

## Try it

From the repository root:

```sh
go run ./cmd/gograph call -C examples/bookshop overview
go run ./cmd/gograph call -C examples/bookshop implements '{"name":"store.Repository"}'
go run ./cmd/gograph call -C examples/bookshop trace '{"name":"PlaceOrder","depth":3}'
go run ./cmd/gograph call -C examples/bookshop impact '{"names":["store.Repository.Save"]}'
```

## Preliminary token comparison (2026-12-10)

These numbers are **preliminary**, not the M5 benchmark: scripted and approximate. The **grep**
column is the searches plus the whole-file reads an agent needs to *confirm* the answer. The
**gograph** column is the one tool answer. Both are counted as bytes/4.

| Question | grep + read: calls | grep + read: tokens | gograph: tokens | Ratio |
|----------|-------------------|---------------------|-----------------|-------|
| Who implements `store.Repository`? | 6 | 1466 | 54 | 27× |
| Call chain up to `PlaceOrder` (depth 3) | 4 | 867 | 69 | 13× |
| What breaks if `Repository.Save` changes? | 6 | 1678 | 87 | 19× |
| Who implements `http.Handler`? | 2 | 644 | 27 | 24× |
| API of package `orders` | 2 | 668 | 157 | 4× |
| Where is `ErrNotFound` used? | 1 | 91 | 82 | ~1× |
| `PlaceOrder` signature, doc, caller count | 2 | 456 | 58 | 8× |

Honest reading of the table:

- **The gains are on structural questions.** These are implementations, call chains through
  interfaces, and blast radius. Grep can only approximate them, and then the files must be
  read to check.
- **A plain "where is X used" is a tie.** Grep's output is already compact there.
- **This module's files are small.** In a real codebase each confirming read costs more, so
  the ratios should grow. M5 has to show that.
- **Not counted:** the tool schemas (~900 tokens per request, usually prompt-cached) and the
  agent's own reasoning tokens. One tool call instead of 2–6 also saves round trips.
- **Bias of the method.** The confirming reads on the grep side were picked by hand. The
  gograph side trusts its answer and reads nothing. An agent might read fewer files and accept
  a guess, or read more files.
- **Correctness is pinned separately.** These outputs are goldens in
  `internal/mcpserver/testdata/bookshop/`.

Reproduce: `go build -o /tmp/gograph ../../cmd/gograph && GOGRAPH=/tmp/gograph bash compare.sh`.
