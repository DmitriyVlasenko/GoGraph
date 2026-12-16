---
name: gograph
description: Use the gograph MCP server for compiler-accurate Go structural queries (implements, callers/callees trace, references, change impact, package API, and module overview) instead of multi-file grep + read.
---

# gograph — Go Code Intelligence

When working in a Go module (`go.mod` present), prefer the `gograph` MCP tools over `grep` + file reading for structural questions:

- `overview` — map an unfamiliar module (packages, entry points, hubs, key interfaces).
- `implements` — exact interface satisfaction (`T` and `*T`, embedding, generics, `*_test`).
- `trace` — call tree (`in` callers / `out` callees) with SSA/VTA dynamic dispatch (`[dyn]`), unresolved interface dispatch (`[iface]`), and func-value references (`[ref]`).
- `impact` — blast radius of symbols or your live `git diff` (`diff="HEAD"` / `diff="main"`), including affected packages and tests to run.
- `refs` — all callers and references grouped by file (tests included).
- `symbol` / `package` / `search` — declaration cards, exported package APIs, and camelCase/prefix lookup.

## Trusting results

Answers come from `go/packages` + `go/types` (+ SSA/VTA) and auto-reindex when files change. Everything unmarked (not `[dyn]` or `[iface]`) is compiler-proven and includes `*_test` files — avoid re-checking complete answers with `grep` unless the output shows truncation (`N more`) or load/type errors.

Keep anchored `grep` for raw text searches (strings, comments, config keys) or single-line definition lookups.

## Prerequisite

Requires the `gograph` binary on `PATH`:

```sh
go install github.com/DmitriyVlasenko/GoGraph/cmd/gograph@latest
```

Or download a prebuilt binary from https://github.com/DmitriyVlasenko/GoGraph/releases.
