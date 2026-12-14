# gograph

A compiler-accurate code graph of a Go module, for AI agents and for humans.

- **For agents:** an MCP server. It answers questions like "who implements this interface",
  "who calls this", "what breaks if I change it" and "what is in this package" in a few hundred
  tokens, instead of a dozen `grep` + file reads.
- **For humans** you can explore the code in 3D or trace services on a dark
  architecture board. The agent lens shows which parts of the code your agent queries.

The graph is built by the Go type checker (`go/packages`, `go/types`, SSA), not by text
matching. Implicit interface satisfaction, embedding, generics and dynamic dispatch are
resolved, not guessed.

> Status: early development.

## Build

```sh
go build ./...
go test ./...
go run ./cmd/gograph version
```

## Use it in your project

Build the binary from this repo and put it on your PATH. There is no published module path yet,
so `go install …@latest` does not work. Then, in the folder you open Claude Code in, run:

```sh
gograph install          # or: gograph install ./backend, for a module in a subdirectory
```

This adds a `gograph` server to `.mcp.json` and keeps any other servers there. Restart Claude
Code and approve the server. Running the command again changes nothing. An existing `gograph`
entry with other flags, such as `--viz`, is replaced only with `--force`. The command also
prints the setup for other MCP clients. It also prints a four-line snippet for `CLAUDE.md` or
`AGENTS.md` that tells agents to use the graph before grep.

## Try it

```sh
go run ./cmd/gograph call -C examples/bookshop implements '{"name":"store.Repository"}'
go run ./cmd/gograph call -C examples/bookshop trace '{"name":"PlaceOrder","depth":3}'
```

`gograph serve examples/bookshop` serves the 3D graph at http://127.0.0.1:7777/.
Choose **Architecture** for the four-component Overview. Select **POST /orders**
to trace the handler, then select `PlaceOrder` to inspect its calls. Use
**Detailed** for the package board and double-click `orders` for symbols.

`gograph mcp [dir]` serves the same tools to an MCP client. This repo's `.mcp.json` does that
for Claude Code. A scripted token benchmark compared 20 questions against grep and file
reads, including cases where grep wins.

`gograph mcp --viz 127.0.0.1:7780 [dir]` also serves the 3D view, with the **agent lens**: open
http://127.0.0.1:7780/ while your agent works, and each tool call lights up the code it asked
about, with a feed of calls and the tokens they cost. Use a port no other process holds (the
standalone viewer defaults to 7777): if it is taken, the tools still work, the view is missing,
and the only trace is a warning in the MCP server's log.

With `mcp --viz`, open Architecture and ask the agent to use
`architecture_snapshot` to explain
the current board or a specific route. The tool returns a numbered diagram
and a source key. Set `image: false` for the key alone.

## Try the architecture board

Run a demo from the repository root. Each works without an AI client.

```sh
go run ./cmd/gograph serve --addr 127.0.0.1:7885 examples/checkout
go run ./cmd/gograph serve --addr 127.0.0.1:7782 examples/login
go run ./internal/devtools/lensdemo -addr 127.0.0.1:7781 -gap 3s examples/bookshop
```

- [Checkout · Services](http://127.0.0.1:7885/#architecture?mode=services)
  maps the API and worker to PostgreSQL, Kafka and Redis. Select Kafka and
  **All call sites** to find producers and consumers. **Browse all** searches
  beyond the visible cards. [POST /orders](http://127.0.0.1:7885/#architecture?mode=flow&route=POST+/orders)
  isolates the handler's dependencies. Go may download the example's client
  libraries on first use. No running database or broker is required.
- [Login](http://127.0.0.1:7782/#architecture) shows two programs. Select
  the dashed `POST /login` link to see the HTTP client call and the matching
  registration. A match suggests a possible destination. Deployment routing is unknown.
- [Bookshop](http://127.0.0.1:7781/#architecture) shows one program. The demo
  runs a script that calls MCP tools every three seconds. Amber highlights
  identify the code each tool touched. They do not measure application traffic.

Drag a card to move it or drag the background to pan. Zoom with the wheel.
Press `/` to search this view, Enter to cycle through matches, `F` to fit and
Escape to step back. **Reset layout** discards this view's saved positions.

## Export a diagram

`gograph diagram` prints an Architecture view as Mermaid in Markdown. GitHub renders it in a
README, a pull request or an issue, so the picture can live next to the code without a running
viewer. Solid arrows are proven by the type checker. Possible links (`[dyn]`, `[iface]`, an
inferred HTTP match) are dashed and labelled. The caption says what the view leaves out.

```sh
go run ./cmd/gograph diagram --view services examples/checkout
go run ./cmd/gograph diagram --view flow --route "POST /orders" examples/bookshop
go run ./cmd/gograph diagram --view detailed --service example.com/bookshop/cmd/bookshop.main examples/bookshop
```

The views are `overview` (the default), `flow`, `services` and `detailed`. `--possible` adds
dynamic dispatch to Overview and Request Flow. `--raw` prints the bare flowchart. Overview and
Services say the most about a module with HTTP routes, databases or brokers. For a CLI or a
library, use `detailed`. The first command prints:

```mermaid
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
  n0 -->|"query"| n4
  %% cmd/api/main.go:44
  n0 -->|"publish"| n1
  %% cmd/api/main.go:53
  n0 -->|"read"| n2
  %% cmd/worker/main.go:26
  n3 -->|"consume"| n1
  %% cmd/worker/main.go:30
  n3 -->|"write"| n2
```

Generated by `gograph diagram --view services` from example.com/checkout. Every arrow is proven by the Go type checker. A technology box groups every client of that technology; it does not show that they share one instance.
