package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gograph/internal/graph"
	"gograph/internal/query"
	"gograph/internal/render"
)

// Tool inputs. Optional fields carry omitempty so the inferred schema does
// not require them; descriptions are kept to what is not obvious, because
// every agent turn pays for these schemas.

type noInput struct{}

type searchInput struct {
	Query   string `json:"query" jsonschema:"name or part of it; camelCase initials work"`
	Kind    string `json:"kind,omitempty" jsonschema:"func, method, struct, interface, type, alias, field, var, const or package"`
	Package string `json:"package,omitempty" jsonschema:"package path prefix"`
	Limit   int    `json:"limit,omitempty"`
	Offset  int    `json:"offset,omitempty"`
}

type symbolInput struct {
	Name   string `json:"name"`
	Source bool   `json:"source,omitempty" jsonschema:"include the declaration's source"`
}

type traceInput struct {
	Name      string `json:"name"`
	Direction string `json:"direction,omitempty" jsonschema:"in (callers, default) or out (callees)"`
	Depth     int    `json:"depth,omitempty" jsonschema:"1-5, default 2"`
	Tests     bool   `json:"tests,omitempty" jsonschema:"include test code"`
	Limit     int    `json:"limit,omitempty"`
}

type nameInput struct {
	Name string `json:"name"`
}

type refsInput struct {
	Name   string `json:"name"`
	Limit  int    `json:"limit,omitempty"`
	Offset int    `json:"offset,omitempty"`
}

type packageInput struct {
	Path string `json:"path" jsonschema:"e.g. shapes or cmd/demo"`
}

type impactInput struct {
	Names []string `json:"names"`
	Depth int      `json:"depth,omitempty" jsonschema:"1-5, default 3"`
}

func registerTools(s *Server, srv *mcp.Server) {
	add(s, srv, "overview", "Module map: packages, entry points, most-called symbols, main interfaces. Call first in an unfamiliar repo.",
		func(e *query.Engine, _ noInput) string {
			return render.Overview(e, e.Overview())
		})

	add(s, srv, "search", "Find Go declarations by name: exact, prefix, camelCase initials, substring.",
		func(e *query.Engine, in searchInput) string {
			res, err := e.Search(query.SearchOpts{Query: in.Query, Kind: in.Kind, Package: in.Package, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				return err.Error() + "\n"
			}
			return render.Search(e, in.Query, res, in.Offset)
		})

	add(s, srv, "symbol", "One declaration: signature, doc, location, members, implements, usage counts; source=true adds its code.",
		func(e *query.Engine, in symbolInput) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				return render.Unresolved(e, r)
			}
			return render.Symbol(e, e.Symbol(r.ID, in.Source))
		})

	add(s, srv, "trace", "Call tree of a func or method: callers (in) or callees (out), including possible calls through interfaces.",
		func(e *query.Engine, in traceInput) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				return render.Unresolved(e, r)
			}
			dir := strings.ToLower(strings.TrimSpace(in.Direction))
			if dir != "" && dir != "in" && dir != "out" {
				return fmt.Sprintf("direction must be in or out, not %q\n", in.Direction)
			}
			return render.Trace(e, e.Trace(r.ID, query.TraceOpts{Out: dir == "out", Depth: in.Depth, Tests: in.Tests, Limit: in.Limit}))
		})

	add(s, srv, "implements", "For an interface: the types implementing it. For a type: the interfaces it satisfies. Exact, from the type checker.",
		func(e *query.Engine, in nameInput) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				return render.Unresolved(e, r)
			}
			switch k := e.Node(r.ID).Kind; k {
			case graph.KindInterface, graph.KindStruct, graph.KindType:
			default:
				return fmt.Sprintf("%s is a %s; implements takes an interface or a named type\n", e.Name(r.ID), k)
			}
			return render.Implements(e, e.Implements(r.ID))
		})

	add(s, srv, "refs", "Every use of a symbol (calls and references), grouped by file, with the line's code.",
		func(e *query.Engine, in refsInput) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				return render.Unresolved(e, r)
			}
			return render.Refs(e, r.ID, e.Refs(r.ID, in.Offset, in.Limit), in.Offset)
		})

	add(s, srv, "package", "A package's API, imports and importers, without reading its files.",
		func(e *query.Engine, in packageInput) string {
			id, ok := e.FindPackage(in.Path)
			if !ok {
				return fmt.Sprintf("no package %q in this module (see overview)\n", in.Path)
			}
			return render.Package(e, e.Package(id))
		})

	add(s, srv, "impact", "What changing these symbols affects: direct and transitive users, packages, tests.",
		func(e *query.Engine, in impactInput) string {
			var ids []graph.NodeID
			var problems []string
			for _, name := range in.Names {
				r := e.Resolve(name)
				if !r.OK() {
					problems = append(problems, strings.TrimSuffix(render.Unresolved(e, r), "\n"))
					continue
				}
				ids = append(ids, r.ID)
			}
			out := strings.Join(problems, "\n")
			if out != "" {
				out += "\n"
			}
			if len(ids) == 0 {
				if out == "" {
					return "names is empty\n"
				}
				return out
			}
			return out + render.Impact(e, e.Impact(ids, in.Depth))
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "reindex", Description: "Rebuild the graph now. Rarely needed: tools reindex automatically when files change."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, any, error) {
			start := time.Now()
			e, note, err := s.engine(ctx, true)
			if err != nil {
				return text(err.Error(), true), nil, nil
			}
			st := e.G.Stats()
			out := fmt.Sprintf("indexed %s in %.1fs: %d symbols, %d edges\n", e.G.Module, time.Since(start).Seconds(), st.Symbols, st.Edges)
			if strings.HasPrefix(note, "stale") {
				out = note + "\n"
			}
			return text(out, false), nil, nil
		})
}

// add registers a read-only tool whose handler renders text from a fresh
// engine. There is no output schema: results are text, which is cheaper
// for agents than JSON.
func add[In any](s *Server, srv *mcp.Server, name, desc string, run func(*query.Engine, In) string) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: desc},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			e, note, err := s.engine(ctx, false)
			if err != nil {
				return text(err.Error(), true), nil, nil
			}
			out := run(e, in)
			if note != "" {
				out = note + "\n" + out
			}
			return text(out, false), nil, nil
		})
}

func text(s string, isErr bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}, IsError: isErr}
}
