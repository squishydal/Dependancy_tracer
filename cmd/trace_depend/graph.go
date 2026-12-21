package main

import (
	"fmt"
	"sort"
	"strings"
)

// Key identifies a package inside one ecosystem. Name is normalized,
// so two spellings of one package share a node.
type Key struct {
	Ecosystem string
	Name      string
}

func (k Key) String() string { return k.Ecosystem + ":" + k.Name }

// Node is a package. It is local when the scanner found a manifest
// that declares it, and external otherwise.
type Node struct {
	Key
	// Display keeps the first spelling seen.
	Display   string
	Versions  map[string]bool
	Manifests []string
	Out       []*Edge
	In        []*Edge
}

// Local reports whether a scanned manifest declares this node.
func (n *Node) Local() bool { return len(n.Manifests) > 0 }

// VersionList returns the known versions in sorted order.
func (n *Node) VersionList() []string {
	vs := make([]string, 0, len(n.Versions))
	for v := range n.Versions {
		vs = append(vs, v)
	}
	sort.Strings(vs)
	return vs
}

// Edge says From requires To. Source is the file that says so.
type Edge struct {
	From, To   *Node
	Constraint string
	Scope      Scope
	Locked     string
	Source     string
	// Lock is true when Source is a lock file.
	Lock bool
}

// Graph owns all nodes and edges.
type Graph struct {
	nodes map[Key]*Node
	seen  map[edgeKey]bool
}

type edgeKey struct {
	from, to *Node
	source   string
	scope    Scope
}

// NewGraph returns an empty graph.
func NewGraph() *Graph {
	return &Graph{nodes: map[Key]*Node{}, seen: map[edgeKey]bool{}}
}

func (g *Graph) node(ecosystem, name string) *Node {
	k := Key{ecosystem, normFor(ecosystem)(name)}
	n := g.nodes[k]
	if n == nil {
		n = &Node{Key: k, Display: name, Versions: map[string]bool{}}
		g.nodes[k] = n
	}
	return n
}

func (g *Graph) link(
	from, to *Node, d Dep, locked, source string, lock bool,
) {
	k := edgeKey{from, to, source, d.Scope}
	if g.seen[k] {
		return
	}
	g.seen[k] = true
	e := &Edge{from, to, d.Constraint, d.Scope, locked, source, lock}
	from.Out = append(from.Out, e)
	to.In = append(to.In, e)
}

// Add merges one manifest into the graph.
func (g *Graph) Add(m Manifest) {
	root := g.node(m.Ecosystem, m.Name)
	root.Manifests = append(root.Manifests, m.Path)
	if m.Version != "" {
		root.Versions[m.Version] = true
	}
	for _, d := range m.Deps {
		to := g.node(m.Ecosystem, d.Name)
		g.link(root, to, d, m.Locked[d.Name], m.Path, false)
	}

	resolved := map[string]string{}
	for _, p := range m.Lock {
		if _, ok := resolved[p.Name]; !ok {
			resolved[p.Name] = p.Version
		}
	}
	for _, p := range m.Lock {
		n := g.node(m.Ecosystem, p.Name)
		if n == root {
			continue
		}
		if p.Version != "" {
			n.Versions[p.Version] = true
		}
		for _, d := range p.Deps {
			v := d.Resolved
			if v == "" {
				v = resolved[d.Name]
			}
			to := g.node(m.Ecosystem, d.Name)
			g.link(n, to, d, v, m.LockPath, true)
		}
	}
}

// Nodes returns all nodes ordered by ecosystem and name.
func (g *Graph) Nodes() []*Node {
	out := make([]*Node, 0, len(g.nodes))
	for _, n := range g.nodes {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Key, out[j].Key
		if a.Ecosystem != b.Ecosystem {
			return a.Ecosystem < b.Ecosystem
		}
		return a.Name < b.Name
	})
	return out
}

// Find resolves a user query to one node. The query is a full name,
// a trailing part of a name such as "zapcore" for "bfitech/zapcore",
// or "ecosystem:name". An empty ecosystem matches all of them.
func (g *Graph) Find(query, ecosystem string) (*Node, error) {
	if i := strings.Index(query, ":"); i > 0 &&
		g.knownEcosystem(query[:i]) {
		ecosystem, query = query[:i], query[i+1:]
	}
	hits := g.match(ecosystem, func(n *Node) bool {
		q := normFor(n.Ecosystem)(query)
		return n.Name == q || n.Display == query
	})
	if len(hits) == 0 {
		hits = g.match(ecosystem, func(n *Node) bool {
			q := normFor(n.Ecosystem)(query)
			return strings.HasSuffix(n.Name, "/"+q) ||
				strings.HasSuffix(n.Name, ":"+q)
		})
	}
	return onlyOne(query, hits)
}

// match returns the nodes of one ecosystem, or of all when the
// ecosystem is empty, that satisfy ok.
func (g *Graph) match(ecosystem string, ok func(*Node) bool) []*Node {
	var hits []*Node
	for _, n := range g.Nodes() {
		if (ecosystem == "" || n.Ecosystem == ecosystem) && ok(n) {
			hits = append(hits, n)
		}
	}
	return hits
}

func onlyOne(query string, hits []*Node) (*Node, error) {
	switch len(hits) {
	case 0:
		return nil, fmt.Errorf("no package matches %q", query)
	case 1:
		return hits[0], nil
	}
	names := make([]string, len(hits))
	for i, n := range hits {
		names[i] = n.Key.String()
	}
	return nil, fmt.Errorf("%q is ambiguous, use one of: %s",
		query, strings.Join(names, ", "))
}

func (g *Graph) knownEcosystem(s string) bool {
	for _, p := range Parsers {
		if p.Ecosystem == s {
			return true
		}
	}
	return false
}
