// Package graph is the in-memory code graph. It is the contract between the
// indexer, which writes it, and the query, MCP and viewer layers, which only
// read it. Nothing outside internal/index may depend on go/types; when a layer
// needs a fact, add it here.
package graph

import (
	"fmt"
	"iter"
	"slices"
	"strings"
)

// NodeID indexes Graph.Nodes. Zero is reserved and never refers to a node.
type NodeID uint32

// Kind is the kind of a node.
type Kind uint8

const (
	KindInvalid   Kind = iota
	KindPackage        // one per package (its test variant is merged in)
	KindFile           // one per .go file of the module
	KindFunc           // top-level function
	KindMethod         // method with a receiver, or an interface method
	KindStruct         // named struct type
	KindInterface      // named interface type
	KindType           // named type whose underlying type is neither struct nor interface
	KindAlias          // type alias
	KindField          // struct field
	KindVar            // package-level variable
	KindConst          // package-level constant
	kindCount
)

var kindNames = [kindCount]string{
	"invalid", "package", "file", "func", "method", "struct",
	"interface", "type", "alias", "field", "var", "const",
}

func (k Kind) String() string {
	if k < kindCount {
		return kindNames[k]
	}
	return fmt.Sprintf("Kind(%d)", k)
}

// EdgeKind is the kind of a relation between two nodes.
type EdgeKind uint8

const (
	EdgeInvalid    EdgeKind = iota
	EdgeContains            // package→file, file→decl, type→method/field
	EdgeImports             // package→package
	EdgeCalls               // func/method→func/method
	EdgeReferences          // any non-call use of a declaration
	EdgeImplements          // concrete named type→interface
	EdgeEmbeds              // struct/interface→embedded type
	EdgeTests               // test func→subject; always FlagHeuristic
	EdgeRegisters           // framework registration→callback; not an execution edge
	edgeKindCount
)

var edgeKindNames = [edgeKindCount]string{
	"invalid", "contains", "imports", "calls", "references", "implements", "embeds", "tests", "registers",
}

func (k EdgeKind) String() string {
	if k < edgeKindCount {
		return edgeKindNames[k]
	}
	return fmt.Sprintf("EdgeKind(%d)", k)
}

// EdgeFlag qualifies an edge. Flags combine.
type EdgeFlag uint8

const (
	FlagDynamic   EdgeFlag = 1 << iota // call through an interface or func value, resolved by call-graph analysis
	FlagGo                             // call site is in a go statement
	FlagDefer                          // call site is in a defer statement
	FlagPointer                        // implements holds only for *T, not T
	FlagHeuristic                      // inferred, not proven by the type checker
	FlagTest                           // the edge originates in a _test.go file
	FlagRPCWiring                      // module-wide gRPC reference or dispatch; program walks use registrations instead
	FlagSomeArgs                       // implements holds only for some type arguments of a generic type
)

var flagNames = [...]string{"dyn", "go", "defer", "ptr", "guess", "test", "rpc", "some"}

// String renders the flags as a comma-separated list in a fixed order, e.g.
// "go,test"; it is empty when no flag is set.
func (f EdgeFlag) String() string {
	var parts []string
	for i, name := range flagNames {
		if f&(1<<i) != 0 {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, ",")
}

// Node is a declaration, file or package.
type Node struct {
	ID       NodeID
	Kind     Kind
	Name     string // short name, e.g. "Area"
	QName    string // identity: full import path + Go notation, e.g. "example.com/fixture/shapes.(*Square).Area"; render shortens it for display
	Pkg      string // full import path of the package, e.g. "example.com/fixture/shapes"
	File     string // slash-separated path relative to the module root; empty for external nodes
	Line     int32  // first line of the declaration, 1-based; 0 if unknown
	EndLine  int32  // last line of the declaration
	Sig      string // rendered signature or type expression
	Doc      string // first sentence of the doc comment
	Exported bool
	Test     bool // declared in a _test.go file
	External bool // stub for a symbol outside the main module, e.g. fmt.Stringer
}

// Edge is a directed relation From→To.
type Edge struct {
	From  NodeID
	To    NodeID
	Kind  EdgeKind
	Flags EdgeFlag
	Line  int32 // line of the call or reference site in From's file; 0 if not applicable
}

// Has reports whether all of the given flags are set on e.
func (e Edge) Has(f EdgeFlag) bool { return e.Flags&f == f }

// Site is a typed, non-test integration call or client initializer. Keep only the safe parts of
// constant arguments, never URLs, connection strings or request payloads.
type Site struct {
	Owner, Handler       NodeID // Handler is a known registration or task callback, if named
	Line                 int32
	Kind                 string // route, listen, http, sql or client
	Method, Path, Driver string // empty for computed or unsupported values
	Product, Action, API string // approved client evidence, never connection arguments
	PathSuffix           string // known route suffix when the full Path cannot be established
}

// ImportSite points to one production import within the module.
type ImportSite struct {
	File NodeID
	Line int32
}

// Graph is a directed multigraph of Go code entities.
//
// Nodes, Edges, Sites and ImportSites are persisted. The lookup indexes are derived;
// after decoding a Graph from storage, call BuildIndexes.
type Graph struct {
	Module      string // module path, e.g. "example.com/fixture"
	Nodes       []Node // Nodes[0] is a zero sentinel so that NodeID 0 is never valid
	Edges       []Edge
	Sites       []Site
	ImportSites map[[2]NodeID]ImportSite // importing and imported package IDs

	byQName map[string]NodeID
	out     [][]int32 // node ID → indices into Edges where From == node
	in      [][]int32 // node ID → indices into Edges where To == node
}

// New returns an empty graph for the given module.
func New(module string) *Graph {
	g := &Graph{Module: module}
	g.BuildIndexes()
	return g
}

// BuildIndexes rebuilds the derived lookup structures from Nodes and Edges.
func (g *Graph) BuildIndexes() {
	if len(g.Nodes) == 0 {
		g.Nodes = []Node{{}} // sentinel
	}
	g.byQName = make(map[string]NodeID, len(g.Nodes))
	g.out = make([][]int32, len(g.Nodes))
	g.in = make([][]int32, len(g.Nodes))
	for i := 1; i < len(g.Nodes); i++ {
		g.byQName[g.Nodes[i].QName] = NodeID(i)
	}
	for i, e := range g.Edges {
		g.out[e.From] = append(g.out[e.From], int32(i))
		g.in[e.To] = append(g.in[e.To], int32(i))
	}
}

// AddNode inserts n and returns its ID. QName is the identity of a node: if a
// node with the same QName exists, its ID is returned and n is discarded. This
// makes it safe to add external stubs repeatedly.
func (g *Graph) AddNode(n Node) NodeID {
	if n.QName == "" {
		panic("graph: AddNode with empty QName")
	}
	if id, ok := g.byQName[n.QName]; ok {
		return id
	}
	id := NodeID(len(g.Nodes))
	n.ID = id
	g.Nodes = append(g.Nodes, n)
	g.byQName[n.QName] = id
	g.out = append(g.out, nil)
	g.in = append(g.in, nil)
	return id
}

// AddEdge inserts e. Both endpoints must already exist.
func (g *Graph) AddEdge(e Edge) {
	if !g.valid(e.From) || !g.valid(e.To) {
		panic(fmt.Sprintf("graph: AddEdge with unknown endpoint %d→%d", e.From, e.To))
	}
	i := int32(len(g.Edges))
	g.Edges = append(g.Edges, e)
	g.out[e.From] = append(g.out[e.From], i)
	g.in[e.To] = append(g.in[e.To], i)
}

func (g *Graph) valid(id NodeID) bool { return id > 0 && int(id) < len(g.Nodes) }

// Lookup returns the ID of the node with the given qualified name.
func (g *Graph) Lookup(qname string) (NodeID, bool) {
	id, ok := g.byQName[qname]
	return id, ok
}

// Node returns the node with the given ID, or nil if the ID is invalid.
func (g *Graph) Node(id NodeID) *Node {
	if !g.valid(id) {
		return nil
	}
	return &g.Nodes[id]
}

// Out yields edges leaving id, restricted to the given kinds (all kinds if none given).
func (g *Graph) Out(id NodeID, kinds ...EdgeKind) iter.Seq[Edge] {
	return g.edges(g.out, id, kinds)
}

// In yields edges entering id, restricted to the given kinds (all kinds if none given).
func (g *Graph) In(id NodeID, kinds ...EdgeKind) iter.Seq[Edge] {
	return g.edges(g.in, id, kinds)
}

func (g *Graph) edges(adj [][]int32, id NodeID, kinds []EdgeKind) iter.Seq[Edge] {
	return func(yield func(Edge) bool) {
		if !g.valid(id) {
			return
		}
		for _, i := range adj[id] {
			e := g.Edges[i]
			if len(kinds) > 0 && !slices.Contains(kinds, e.Kind) {
				continue
			}
			if !yield(e) {
				return
			}
		}
	}
}

// Stats summarises the graph size.
type Stats struct {
	Nodes   int
	Edges   int
	ByKind  map[Kind]int
	ByEdge  map[EdgeKind]int
	Symbols int // declarations: everything except packages, files and external stubs
}

// Stats computes node and edge counts.
func (g *Graph) Stats() Stats {
	s := Stats{
		Nodes:  len(g.Nodes) - 1,
		Edges:  len(g.Edges),
		ByKind: make(map[Kind]int),
		ByEdge: make(map[EdgeKind]int),
	}
	for _, n := range g.Nodes[1:] {
		s.ByKind[n.Kind]++
		if n.Kind != KindPackage && n.Kind != KindFile && !n.External {
			s.Symbols++
		}
	}
	for _, e := range g.Edges {
		s.ByEdge[e.Kind]++
	}
	return s
}
