package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
	"github.com/DmitriyVlasenko/GoGraph/internal/render"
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
	Names []string `json:"names,omitempty"`
	Diff  string   `json:"diff,omitempty" jsonschema:"instead of names: a git ref such as HEAD or main; uses what changed since it, uncommitted included"`
	Depth int      `json:"depth,omitempty" jsonschema:"1-5, default 3"`
}

func registerTools(s *Server, srv *mcp.Server) {
	add(s, srv, "overview", "Module map: packages, entry points, most-called symbols, main interfaces. Call first in an unfamiliar repo.",
		func(_ context.Context, e *query.Engine, _ noInput, t *touch) string {
			o := e.Overview()
			t.Hit(o.Entries...)
			for _, h := range append(slices.Clone(o.Hubs), o.Ifaces...) {
				t.Hit(h.ID)
			}
			return render.Overview(e, o)
		})

	add(s, srv, "search", "Find Go declarations by name: exact, prefix, camelCase initials, substring.",
		func(_ context.Context, e *query.Engine, in searchInput, t *touch) string {
			res, err := e.Search(query.SearchOpts{Query: in.Query, Kind: in.Kind, Package: in.Package, Limit: in.Limit, Offset: in.Offset})
			if err != nil {
				t.Miss()
				return err.Error() + "\n"
			}
			t.Hit(res.Hits...)
			return render.Search(e, in.Query, res, in.Offset)
		})

	add(s, srv, "symbol", "One declaration: signature, doc, location, members, implements, usage counts; source=true adds its code.",
		func(_ context.Context, e *query.Engine, in symbolInput, t *touch) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				t.Miss()
				return render.Unresolved(e, r)
			}
			t.Focus(r.ID)
			return render.Symbol(e, e.Symbol(r.ID, in.Source))
		})

	add(s, srv, "trace", "Call tree of a func or method: callers (in) or callees (out), including possible calls through interfaces.",
		func(_ context.Context, e *query.Engine, in traceInput, t *touch) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				t.Miss()
				return render.Unresolved(e, r)
			}
			dir := strings.ToLower(strings.TrimSpace(in.Direction))
			if dir != "" && dir != "in" && dir != "out" {
				t.Miss()
				return fmt.Sprintf("direction must be in or out, not %q\n", in.Direction)
			}
			tr := e.Trace(r.ID, query.TraceOpts{Out: dir == "out", Depth: in.Depth, Tests: in.Tests, Limit: in.Limit})
			t.Focus(r.ID)
			t.steps(tr.Root)
			return render.Trace(e, tr)
		})

	add(s, srv, "implements", "For an interface: the types implementing it. For a type: the interfaces it satisfies. Exact, from the type checker.",
		func(_ context.Context, e *query.Engine, in nameInput, t *touch) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				t.Miss()
				return render.Unresolved(e, r)
			}
			t.Focus(r.ID)
			switch k := e.Node(r.ID).Kind; k {
			case graph.KindInterface, graph.KindStruct, graph.KindType:
			default:
				return fmt.Sprintf("%s is a %s; implements takes an interface or a named type\n", e.Name(r.ID), k)
			}
			impl := e.Implements(r.ID)
			for _, l := range impl.Links {
				t.Hit(l.ID)
			}
			t.Hit(impl.Embeds...)
			t.Hit(impl.EmbeddedIn...)
			return render.Implements(e, impl)
		})

	add(s, srv, "refs", "Every use of a symbol (calls and references), tests included, grouped by file, with the line's code.",
		func(_ context.Context, e *query.Engine, in refsInput, t *touch) string {
			r := e.Resolve(in.Name)
			if !r.OK() {
				t.Miss()
				return render.Unresolved(e, r)
			}
			refs := e.Refs(r.ID, in.Offset, in.Limit)
			t.Focus(r.ID)
			for _, it := range refs.Items {
				t.Hit(it.From)
			}
			return render.Refs(e, r.ID, refs, in.Offset)
		})

	add(s, srv, "package", "A package's API, imports and importers, without reading its files.",
		func(_ context.Context, e *query.Engine, in packageInput, t *touch) string {
			id, ok := e.FindPackage(in.Path)
			if !ok {
				t.Miss()
				return fmt.Sprintf("no package %q in this module (see overview)\n", in.Path)
			}
			t.Focus(id)
			return render.Package(e, e.Package(id))
		})

	add(s, srv, "impact", "What changing these symbols, or a git diff, affects: direct and transitive users, packages, tests to run.",
		func(ctx context.Context, e *query.Engine, in impactInput, t *touch) string {
			if in.Diff != "" {
				return s.impactDiff(ctx, e, in, t)
			}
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
				t.Miss()
				if out == "" {
					return "pass names or diff\n"
				}
				return out
			}
			im := e.Impact(ids, in.Depth)
			t.Focus(im.Targets...)
			for _, h := range append(slices.Clone(im.Direct), im.Transitive...) {
				t.Hit(h.ID)
			}
			t.Hit(im.Tests...)
			t.Hit(im.TestCode...)
			return out + render.Impact(e, im)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "reindex", Description: "Rebuild the graph now. Rarely needed: tools reindex automatically when files change."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in noInput) (*mcp.CallToolResult, any, error) {
			start := time.Now()
			e, note, err := s.engine(ctx, true)
			if err != nil {
				s.publish(nil, "reindex", in, &touch{}, err.Error())
				return text(err.Error(), true), nil, nil
			}
			st := e.G.Stats()
			out := fmt.Sprintf("indexed %s in %.1fs: %d symbols, %d edges\n", e.G.Module, time.Since(start).Seconds(), st.Symbols, st.Edges)
			if strings.HasPrefix(note, "stale") {
				out = note + "\n"
			}
			s.publish(e, "reindex", in, &touch{}, out)
			return text(out, false), nil, nil
		})
}

// impactDiff answers impact for the declarations a working tree changed
// since in.Diff. The diff is read after the engine is fresh, so its new-side
// line numbers match the graph.
func (s *Server) impactDiff(ctx context.Context, e *query.Engine, in impactInput, t *touch) string {
	if len(in.Names) > 0 {
		t.Miss()
		return "pass names or diff, not both\n"
	}
	res, err := s.diff(ctx, e.Root, in.Diff)
	if err != nil {
		t.Miss()
		return s.idx.Sanitize(err.Error()) + "\n"
	}
	c := e.Changes(res.Files)
	var im query.Impact
	if len(c.Targets) > 0 {
		im = e.Impact(c.Targets, in.Depth)
		t.Focus(im.Targets...)
		for _, h := range append(slices.Clone(im.Direct), im.Transitive...) {
			t.Hit(h.ID)
		}
		t.Hit(im.Tests...)
		t.Hit(im.TestCode...)
	} else {
		im.Depth = query.ImpactDepth(in.Depth)
	}
	return render.ImpactDiff(e, res.Base, res.Commit, c, im)
}

// freshInput is a tool input whose answer is matched against the files as
// they are now, so the engine must not be up to the recheck interval old.
type freshInput interface{ fresh() bool }

// fresh: a diff's new-side line numbers must match the graph's spans.
func (in impactInput) fresh() bool { return in.Diff != "" }

// add registers a read-only tool whose handler renders text from a fresh
// engine. There is no output schema: results are text, which is cheaper
// for agents than JSON. run reports the nodes it touched for the agent lens;
// that never changes the text.
func add[In any](s *Server, srv *mcp.Server, name, desc string, run func(context.Context, *query.Engine, In, *touch) string) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: desc},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			var t touch
			get := s.engine
			if f, ok := any(in).(freshInput); ok && f.fresh() {
				get = func(ctx context.Context, _ bool) (*query.Engine, string, error) { return s.use.Fresh(ctx) }
			}
			e, note, err := get(ctx, false)
			if err != nil {
				s.publish(nil, name, in, &t, err.Error())
				return text(err.Error(), true), nil, nil
			}
			out := run(ctx, e, in, &t)
			if note != "" {
				out = note + "\n" + out
			}
			s.publish(e, name, in, &t, out)
			return text(out, false), nil, nil
		})
}

func text(s string, isErr bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}, IsError: isErr}
}
