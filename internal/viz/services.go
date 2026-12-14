package viz

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
	"github.com/DmitriyVlasenko/GoGraph/internal/query"
)

// A technology is an inventory category, never the identity of a remote
// host. The same product in two commands does not establish shared data.
func category(product string) string {
	switch product {
	case "Kafka", "NATS", "AMQP":
		return "messaging"
	case "Redis":
		return "cache"
	case "Prometheus":
		return "metrics"
	case "slog", "Zap", "Zerolog", "Logrus":
		return "logging"
	case "OpenTelemetry", "Sentry":
		return "observability"
	case "gRPC", "ConnectRPC":
		return "rpc"
	case "Amazon S3", "MinIO", "Google Cloud Storage", "Azure Blob Storage":
		return "storage"
	case "Temporal", "Asynq", "cron":
		return "tasks"
	case "Elasticsearch", "OpenSearch":
		return "search"
	default:
		return "database"
	}
}

func (b *board) client(command, from string, s graph.Site, mark string) *Block {
	product := s.Product
	if product == "" {
		product = "SQL"
	}
	id := "tech:" + product
	if b.Mode != "services" && !(b.Mode == "overview" && b.Service == "") {
		id += ":" + command
	}
	if b.Mode == "flow" {
		id += ":" + from
	}
	kind := category(product)
	v := b.block(id, product, kind, "Client dependency")
	detail := s.Action + " · " + s.API
	if s.Path != "" {
		detail += " · " + s.Path
	}
	if s.Kind == "sql" && s.Driver != "" && s.Product != "" {
		detail += " · " + s.Driver
	}
	if mark != "" {
		detail += " · possible " + mark
	}
	handler := b.e.Node(s.Handler)
	if handler != nil && !handler.External {
		detail += " → " + b.e.Name(s.Handler)
	}
	ev := b.evidence(s.Owner, s.Line, detail)
	if b.Mode == "services" {
		ev.Mark = mark
	}
	v.add(ev)
	if v != nil {
		if len(v.Evidence) == 1 {
			v.Mark = mark
		}
		if mark == "" {
			v.Mark = ""
		}
		if !slices.Contains(v.actions, s.Action) && (s.Action != "setup" || len(v.actions) == 0) {
			v.actions = append(v.actions, s.Action)
			if len(v.actions) > 1 && v.actions[0] == "setup" {
				v.actions = v.actions[1:]
			}
			slices.Sort(v.actions)
			v.Detail = strings.Join(v.actions, " · ")
		}
		if handler != nil && !handler.External {
			v.add(b.evidence(s.Handler, 0, "callback"))
		}
	}
	b.connect(from, id, s.Action, mark, ev)
	b.listSite(command, id, product, ev)
	return v
}

func (b *board) listSite(command, group, name string, ev Evidence) {
	if b.Mode == "services" && b.choices != nil {
		b.choices = append(b.choices, Choice{ID: ev.ID, Name: name + " · " + ev.Name + " · " + ev.Detail, Kind: "site", Group: group, Service: command, Location: fmt.Sprintf("%s:%d", ev.File, ev.Line)})
	}
}

func technology(v *Block) bool {
	return v != nil && technologyCategory(v.Kind)
}

func technologyCategory(kind string) bool {
	switch kind {
	case "cache", "database", "messaging", "metrics", "logging", "observability", "rpc", "storage", "tasks", "search":
		return true
	}
	return false
}

// Keep constructors in the inspector. A setup-only client must stay
// visible, but it should not add a parallel line for every active client.
func (b *board) compactSetup() {
	type pair struct{ from, to, mark string }
	active := map[pair]bool{}
	for _, l := range b.Links {
		if l.Label != "setup" && technology(b.blocks[l.Target]) {
			active[pair{l.Source, l.Target, l.Mark}] = true
		}
	}
	b.Links = slices.DeleteFunc(b.Links, func(l *Connection) bool {
		return l.Label == "setup" && active[pair{l.Source, l.Target, l.Mark}]
	})
}

// An already established technology operation needs only one arrow. Keep
// possible call sites as separately labeled evidence on that arrow, and
// keep their full entries in the directory. Without a direct path, retain
// the possible links and their original marks.
func (b *board) compactServiceDispatch() {
	mixed := map[*Connection][]*Connection{}
	b.Links = slices.DeleteFunc(b.Links, func(l *Connection) bool {
		if l.Mark != "dyn" && l.Mark != "iface" || !technology(b.blocks[l.Target]) {
			return false
		}
		direct := b.links[[4]string{l.Source, l.Target, l.Label, ""}]
		if direct == nil {
			return false
		}
		mixed[direct] = append(mixed[direct], l)
		delete(b.links, [4]string{l.Source, l.Target, l.Label, l.Mark})
		return true
	})
	for direct, possible := range mixed {
		// Reserve a sample of each confidence even when one group fills
		// the inspector's evidence cap. Lead with the direct source.
		groups := append([]*Connection{direct}, possible...)
		var evidence []Evidence
		total := 0
		for _, g := range groups {
			total += len(g.Evidence) + g.More
			if len(g.Evidence) != 0 {
				evidence = append(evidence, g.Evidence[0])
			}
		}
		for _, g := range groups {
			n := min(len(g.Evidence), 1+maxLinkEvidence-len(evidence))
			if n > 1 {
				evidence = append(evidence, g.Evidence[1:n]...)
			}
		}
		direct.Evidence = evidence
		direct.More = total - len(evidence)
	}
}

func (b *board) serviceMap(roots []query.Program, q url.Values, budget int) (Architecture, int, string) {
	listing := q.Get("list") == "members"
	if listing {
		b.choices = []Choice{}
	}
	if len(roots) == 0 {
		// A library has no main. Show the production packages with direct
		// integration calls and leave unattached helpers out of this map.
		for _, s := range b.e.G.Sites {
			if s.Kind == "listen" || s.Kind == "route" {
				continue
			}
			n := b.e.Node(s.Owner)
			if n.Test || n.External {
				continue
			}
			if b.blocks[n.Pkg] == nil {
				pkg, _ := b.e.G.Lookup(n.Pkg)
				b.block(n.Pkg, b.e.PkgName(n.Pkg), "package", "Library package").add(b.evidence(pkg, 0, "package"))
			}
			b.integration(n.Pkg, n.Pkg, s, "")
		}
	} else {
		b.system(roots)
		for _, p := range roots {
			v := b.blocks[b.e.Node(p.Main).QName]
			for _, s := range p.Sites {
				if s.Kind == "route" {
					v.Routes++
				}
			}
			if v.Routes > 0 {
				v.Detail = fmt.Sprintf("%d HTTP routes", v.Routes)
				if v.Routes == 1 {
					v.Detail = "1 HTTP route"
				}
			}
		}
	}
	b.compactSetup()
	b.compactServiceDispatch()
	filter := q.Get("category")
	if filter != "" && filter != "http" && !technologyCategory(filter) {
		return Architecture{}, 400, "unknown category"
	}
	if filter != "" {
		keep := map[string]bool{}
		b.Links = slices.DeleteFunc(b.Links, func(l *Connection) bool {
			if b.blocks[l.Target].Kind == filter || filter == "http" && l.Mark == "inferred" {
				keep[l.Source] = true
				keep[l.Target] = true
				return false
			}
			return true
		})
		b.Nodes = slices.DeleteFunc(b.Nodes, func(n *Block) bool {
			if keep[n.ID] || filter == "http" && n.Kind == "service" {
				return false
			}
			delete(b.blocks, n.ID)
			b.Filtered++
			return true
		})
	}
	b.Programs = 0
	var directory []Choice
	for _, n := range b.Nodes {
		if n.Kind == "service" || n.Kind == "command" {
			b.Programs++
		}
		if technology(n) || n.Kind == "http" {
			b.Dependencies++
		}
		if listing && q.Get("group") == "" {
			directory = append(directory, Choice{ID: n.ID, Name: n.Name + " · " + n.Detail, Group: n.ID, Kind: "map"})
		}
	}
	if listing {
		for _, c := range b.choices {
			if b.blocks[c.Group] == nil || b.blocks[c.Service] == nil {
				continue
			}
			// An inferred HTTP call points to another program. Its endpoints
			// may both survive a non-HTTP category filter.
			if filter == "" || filter == "http" || technology(b.blocks[c.Group]) {
				directory = append(directory, c)
			}
		}
		b.page(directory, q)
	}
	if len(b.Nodes) == 0 {
		b.Gap = "No matching service dependencies in this module."
	}
	if !b.bound(q.Get("focus"), budget) {
		return Architecture{}, 404, "unknown focus"
	}
	return b.Architecture, 200, ""
}
