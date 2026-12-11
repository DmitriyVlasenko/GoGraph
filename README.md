# gograph (working name)

A compiler-accurate code graph of a Go module, for AI agents and for humans.

- **For agents:** an MCP server. It answers questions like "who implements this interface",
  "who calls this", "what breaks if I change it" and "what is in this package" in a few hundred
  tokens, instead of a dozen `grep` + file reads.
- **For humans:** an interactive 3D view of the same graph. The agent lens shows, live, which
  parts of the code your agent is looking at.

The graph is built by the Go type checker (`go/packages`, `go/types`, SSA), not by text
matching. Implicit interface satisfaction, embedding, generics and dynamic dispatch are
resolved, not guessed.

> Status: early development. See [docs/ROADMAP.md](docs/ROADMAP.md).

## Docs

- [Architecture](docs/ARCHITECTURE.md)
- [MCP tool contract](docs/MCP_TOOLS.md)
- [Roadmap](docs/ROADMAP.md)
- [Decisions](docs/DECISIONS.md)

## Build

```sh
go build ./...
go test ./...
go run ./cmd/gograph version
```

## Try it

```sh
go run ./cmd/gograph call -C examples/bookshop implements '{"name":"store.Repository"}'
go run ./cmd/gograph call -C examples/bookshop trace '{"name":"PlaceOrder","depth":3}'
```

`gograph serve examples/bookshop` opens the 3D graph at http://127.0.0.1:7777/.

`gograph mcp [dir]` serves the same tools to an MCP client. This repo's `.mcp.json` does that
for Claude Code. See [examples/bookshop](examples/bookshop/README.md) for a first token
comparison against grep.

`gograph mcp --viz 127.0.0.1:7780 [dir]` also serves the 3D view, with the **agent lens**: open
http://127.0.0.1:7780/ while your agent works, and each tool call lights up the code it asked
about, with a feed of calls and the tokens they cost. Use a port no other process holds (the
standalone viewer defaults to 7777): if it is taken, the tools still work, the view is missing,
and the only trace is a warning in the MCP server's log.
