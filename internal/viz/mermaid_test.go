package viz

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var diagramCases = []struct {
	dir, file string
	in        SnapshotInput
	possible  bool
}{
	{"../../examples/bookshop", "bookshop_overview", SnapshotInput{}, false},
	{"../../examples/bookshop", "bookshop_overview_possible", SnapshotInput{}, true},
	{"../../examples/bookshop", "bookshop_post", SnapshotInput{View: "flow", Route: "POST /orders"}, false},
	{"../../examples/bookshop", "bookshop_service", SnapshotInput{View: "detailed", Service: "example.com/bookshop/cmd/bookshop.main"}, false},
	{"../../examples/login", "login_overview", SnapshotInput{}, false},
	{"../../testdata/fixture/services", "services_map", SnapshotInput{View: "services"}, false},
}

var (
	mermaidNode  = regexp.MustCompile(`^  (n\d+)[\[(/{]`)
	mermaidArrow = regexp.MustCompile(`^  (n\d+) (-->|-\.->)(\|"[^"]*"\|)? (n\d+)$`)
	mermaidClass = regexp.MustCompile(`^  class (\S+) (\w+)$`)
	mermaidFaint = regexp.MustCompile(`^  linkStyle (\d+(?:,\d+)*) stroke:#94a3b8,stroke-width:1\.5px,color:#94a3b8,font-size:12px$`)
)

func TestMermaidGolden(t *testing.T) {
	servers := map[string]*Server{}
	for _, c := range diagramCases {
		if servers[c.dir] == nil {
			servers[c.dir], _ = start(t, c.dir)
		}
	}
	for _, c := range diagramCases {
		t.Run(c.file, func(t *testing.T) {
			a, msg := servers[c.dir].Diagram(context.Background(), c.in, c.possible)
			if msg != "" {
				t.Fatal(msg)
			}
			chart, caption := Mermaid(a)
			// Every card is declared once and has one colour, every arrow
			// joins declared cards, and the line style and colour match the
			// link's mark.
			declared := map[string]bool{}
			coloured := map[string]int{}
			solid, dashed := 0, 0
			var dashes, faint []string
			for line := range strings.Lines(chart) {
				line = strings.TrimSuffix(line, "\n")
				if m := mermaidNode.FindStringSubmatch(line); m != nil {
					if declared[m[1]] {
						t.Errorf("%s declared twice", m[1])
					}
					declared[m[1]] = true
				}
				if m := mermaidArrow.FindStringSubmatch(line); m != nil {
					if !declared[m[1]] || !declared[m[4]] {
						t.Errorf("arrow to an undeclared card: %s", line)
					}
					if m[2] == "-->" {
						solid++
					} else {
						dashes = append(dashes, strconv.Itoa(solid+dashed))
						dashed++
						if !strings.Contains(m[3], "[") {
							t.Errorf("dashed arrow does not say why: %s", line)
						}
					}
				}
				if m := mermaidClass.FindStringSubmatch(line); m != nil && m[2] != "possible" {
					for _, id := range strings.Split(m[1], ",") {
						coloured[id]++
					}
				}
				if m := mermaidFaint.FindStringSubmatch(line); m != nil {
					faint = strings.Split(m[1], ",")
				}
			}
			for id := range declared {
				if coloured[id] != 1 {
					t.Errorf("%s has %d colour classes", id, coloured[id])
				}
			}
			if !slices.Equal(dashes, faint) {
				t.Errorf("grey links %v, dashed links %v", faint, dashes)
			}
			proven := 0
			for _, l := range a.Links {
				if l.Mark == "" {
					proven++
				}
			}
			if len(declared) != len(a.Nodes) || solid != proven || dashed > len(a.Links)-proven {
				t.Errorf("%d cards, %d solid, %d dashed for %d nodes, %d proven of %d links:\n%s", len(declared), solid, dashed, len(a.Nodes), proven, len(a.Links), chart)
			}
			if strings.Contains(chart, a.Module+"/") || strings.Contains(chart, "\r") {
				t.Errorf("raw ID or \\r in the chart:\n%s", chart)
			}
			got := chart + "%% " + caption + "\n"
			golden := filepath.Join("testdata", c.file+".golden.mmd")
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run: go test ./internal/viz -update)", err)
			}
			if got != string(want) {
				t.Errorf("diagram differs from %s\n--- got\n%s\n--- want\n%s", golden, got, want)
			}
		})
	}
}

func TestMermaidEscapesAndMarks(t *testing.T) {
	a := Architecture{Mode: "overview", Nodes: []*Block{
		{ID: "a", Name: "end", Kind: "component", Detail: `say "hi" #1 <x> | ` + "`go`",
			Evidence: []Evidence{{File: "a/a.go", Line: 3}, {File: "a/b.go", Line: 4}}, More: 2},
		{ID: "b", Name: "o", Kind: "database", Mark: "dyn"},
		{ID: "c", Name: "x", Kind: "route", Detail: "Route"},
	}, Links: []*Connection{
		{Source: "a", Target: "b", Label: "calls"},
		{Source: "a", Target: "b", Label: "calls", Mark: "dyn"},
		{Source: "c", Target: "a", Label: "GET /a|b", Mark: "inferred"},
		{Source: "a", Target: "missing", Label: "calls"},
	}, Startup: 1}
	chart, caption := Mermaid(a)
	want := `---
config:
  theme: base
  themeVariables:
    edgeLabelBackground: "#1e293b"
    lineColor: "#64748b"
    textColor: "#e2e8f0"
---
flowchart LR
  %% a/a.go:3 (+3)
  n0["end<br/>say #quot;hi#quot; #35;1 #lt;x#gt; #124; #96;go#96;"]
  n1[("o<br/>[dyn]")]
  n2(["x"])
  n0 --> n1
  n2 -.->|"#160;GET /a#124;b [possible HTTP match]#160;"| n0
  classDef route fill:#d1fae5,stroke:#059669,color:#064e3b,stroke-width:1.5px
  class n2 route
  classDef code fill:#ede9fe,stroke:#7c3aed,color:#3b0764,stroke-width:1.5px
  class n0 code
  classDef store fill:#fef3c7,stroke:#d97706,color:#78350f,stroke-width:1.5px
  class n1 store
  classDef possible stroke-dasharray: 5 4
  class n1 possible
  linkStyle default stroke:#64748b,stroke-width:1.5px,color:#e2e8f0,font-size:12px
  linkStyle 1 stroke:#94a3b8,stroke-width:1.5px,color:#94a3b8,font-size:12px
`
	if chart != want {
		t.Errorf("chart\n--- got\n%s\n--- want\n%s", chart, want)
	}
	for _, s := range []string{"Dashed ones are possible", "Unlabelled arrows are calls.", "Not shown: 1 link, 1 startup symbol.", "1 possible link repeats a proven arrow"} {
		if !strings.Contains(caption, s) {
			t.Errorf("caption lacks %q: %s", s, caption)
		}
	}
	if _, caption := Mermaid(Architecture{}); caption != "Every arrow is proven by the Go type checker." {
		t.Errorf("empty board caption: %q", caption)
	}
}

func TestDiagramRefuses(t *testing.T) {
	s, _ := start(t, "../../examples/bookshop")
	for in, want := range map[SnapshotInput]string{
		{View: "current"}:                    "Choose view",
		{View: "flow", Route: "GET /nope"}:   "unknown route",
		{View: "overview", Route: "GET /x"}:  "Invalid view or route.",
		{View: "overview", Focus: "nothing"}: "unknown focus",
	} {
		if a, msg := s.Diagram(context.Background(), in, false); !strings.Contains(msg, want) || len(a.Nodes) != 0 {
			t.Errorf("%+v: %q, %d cards; want %q", in, msg, len(a.Nodes), want)
		}
	}
}
