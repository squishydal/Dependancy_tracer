package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
)

// Options narrows what a query shows.
type Options struct {
	// Reverse follows In edges, so a tree lists who depends on a node.
	Reverse  bool
	MaxDepth int
	NoDev    bool
	// root is where a forward walk started. Set by the walkers.
	root *Node
}

// hidden reports whether a walk from o.root must not follow e. A
// package manager installs the dev requirements of the root project
// only, so a dev requirement written in another package's manifest
// is not part of the root's closure. A dev edge from a lock file is
// different, because there dev says the package itself is reached
// only through the root's dev requirements.
func (o Options) hidden(n *Node, e *Edge) bool {
	if o.NoDev && e.Scope == ScopeDev {
		return true
	}
	walking := o.root != nil && !o.Reverse
	return walking && e.Scope == ScopeDev && !e.Lock && n != o.root
}

func (o Options) edges(n *Node) []*Edge {
	src := n.Out
	if o.Reverse {
		src = n.In
	}
	out := make([]*Edge, 0, len(src))
	for _, e := range src {
		if !o.hidden(n, e) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return o.far(out[i]).Name < o.far(out[j]).Name
	})
	return out
}

// far returns the node on the other side of the edge from the root
// of the walk.
func (o Options) far(e *Edge) *Node {
	if o.Reverse {
		return e.From
	}
	return e.To
}

// short shows a path relative to the working directory when that is
// shorter.
func short(p string) string {
	wd, err := os.Getwd()
	if err != nil {
		return p
	}
	rel, err := filepath.Rel(wd, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return p
	}
	return rel
}

// where names the folder of a local project, or nothing.
func where(n *Node) string {
	if !n.Local() {
		return ""
	}
	return "  [" + short(filepath.Dir(n.Manifests[0])) + "]"
}

func nodeLabel(n *Node) string {
	s := n.Display
	if vs := n.VersionList(); len(vs) > 0 {
		s += "@" + strings.Join(vs, ",")
	}
	return s + where(n)
}

func edgeLabel(e *Edge, o Options) string {
	n := o.far(e)
	s := n.Display
	if o.Reverse {
		s += "  requires"
	}
	if e.Constraint != "" {
		s += " " + e.Constraint
	}
	if e.Locked != "" {
		s += "  [locked " + e.Locked + "]"
	}
	if e.Scope != ScopeRuntime {
		s += "  (" + string(e.Scope) + ")"
	}
	// An edge read from a lock file describes a released version,
	// which may differ from the local source of the same package.
	if strings.Contains(filepath.Base(e.Source), "lock") {
		s += "  <- " + short(e.Source)
	}
	return s + where(n)
}

// treeWriter prints a tree and remembers which nodes it has opened.
type treeWriter struct {
	w        io.Writer
	o        Options
	expanded map[*Node]bool
	onPath   map[*Node]bool
}

// mark returns the note for a node that is not expanded again.
func (t *treeWriter) mark(n *Node) string {
	switch {
	case t.onPath[n]:
		return "  (cycle)"
	case t.expanded[n] && len(t.o.edges(n)) > 0:
		return "  (*)"
	}
	return ""
}

func (t *treeWriter) walk(n *Node, prefix string, depth int) {
	es := t.o.edges(n)
	for i, e := range es {
		branch, pad := "├── ", "│   "
		if i == len(es)-1 {
			branch, pad = "└── ", "    "
		}
		next := t.o.far(e)
		line := prefix + branch + edgeLabel(e, t.o)
		fmt.Fprintln(t.w, line+t.mark(next))
		deep := t.o.MaxDepth > 0 && depth+1 >= t.o.MaxDepth
		if t.onPath[next] || t.expanded[next] || deep {
			continue
		}
		t.expanded[next], t.onPath[next] = true, true
		t.walk(next, prefix+pad, depth+1)
		t.onPath[next] = false
	}
}

// WriteTree prints the dependencies of root, or its dependents when
// Reverse is set. A package that is already on the current path is
// marked "(cycle)". A package whose subtree was already printed is
// marked "(*)" and not expanded again.
func WriteTree(w io.Writer, root *Node, o Options) {
	fmt.Fprintln(w, nodeLabel(root))
	o.root = root
	t := &treeWriter{
		w:        w,
		o:        o,
		expanded: map[*Node]bool{root: true},
		onPath:   map[*Node]bool{root: true},
	}
	t.walk(root, "", 0)
}

// defaultPathDepth is the longest path Paths looks for when
// Options.MaxDepth is not set.
const defaultPathDepth = 12

// pathFinder collects simple paths between two nodes. Each round
// collects the paths that are exactly depth edges long.
type pathFinder struct {
	o      Options
	to     *Node
	limit  int
	depth  int
	found  [][]*Edge
	path   []*Edge
	onPath map[*Node]bool
}

func (f *pathFinder) walk(n *Node) {
	for _, e := range f.o.edges(n) {
		if f.onPath[e.To] || len(f.found) >= f.limit {
			continue
		}
		f.path = append(f.path, e)
		switch {
		case e.To == f.to && len(f.path) == f.depth:
			f.found = append(f.found, append([]*Edge(nil), f.path...))
		case e.To != f.to && len(f.path) < f.depth:
			f.onPath[e.To] = true
			f.walk(e.To)
			f.onPath[e.To] = false
		}
		f.path = f.path[:len(f.path)-1]
	}
}

// Paths returns up to limit simple paths from one node to another,
// following dependency edges. It tries length 1, then 2, and so on,
// so the shortest paths come first even when limit is small.
func (g *Graph) Paths(from, to *Node, o Options, limit int) [][]*Edge {
	o.Reverse = false
	o.root = from
	longest := o.MaxDepth
	if longest == 0 {
		longest = defaultPathDepth
	}
	f := &pathFinder{
		o:      o,
		to:     to,
		limit:  limit,
		onPath: map[*Node]bool{from: true},
	}
	for f.depth = 1; f.depth <= longest; f.depth++ {
		if len(f.found) >= limit {
			break
		}
		f.walk(from)
	}
	return f.found
}

// WritePath prints one path as "a -> b 1.0 -> c 2.0".
func WritePath(w io.Writer, from *Node, path []*Edge) {
	var b strings.Builder
	b.WriteString(from.Display)
	for _, e := range path {
		b.WriteString(" -> " + e.To.Display)
		if e.Constraint != "" {
			b.WriteString(" " + e.Constraint)
		}
		if e.Locked != "" {
			b.WriteString(" [locked " + e.Locked + "]")
		}
		if e.Scope != ScopeRuntime {
			b.WriteString(" (" + string(e.Scope) + ")")
		}
	}
	fmt.Fprintln(w, b.String())
}

// localUsers counts the local projects that depend on n.
func localUsers(n *Node) int {
	count := 0
	for _, e := range n.In {
		if e.From.Local() {
			count++
		}
	}
	return count
}

// WriteList prints one row per local project.
func (g *Graph) WriteList(w io.Writer, o Options) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw,
		"ECOSYSTEM\tNAME\tVERSION\tDEPENDS ON\tUSED BY\tMANIFEST")
	external := 0
	for _, n := range g.Nodes() {
		if !n.Local() {
			external++
			continue
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%s\n",
			n.Ecosystem, n.Display, strings.Join(n.VersionList(), ","),
			len(o.edges(n)), localUsers(n), short(n.Manifests[0]))
	}
	tw.Flush()
	fmt.Fprintf(w, "\n%d external packages. "+
		"USED BY counts local projects only.\n", external)
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// WriteDOT prints the whole graph in Graphviz format.
func (g *Graph) WriteDOT(w io.Writer, o Options) {
	fmt.Fprintln(w, "digraph dependencies {")
	fmt.Fprintln(w, "\trankdir=LR;")
	for _, n := range g.Nodes() {
		if n.Local() {
			fmt.Fprintf(w, "\t%s [shape=box, style=filled];\n",
				quote(n.Key.String()))
		}
	}
	for _, n := range g.Nodes() {
		for _, e := range o.edges(n) {
			fmt.Fprintf(w, "\t%s -> %s [label=%s];\n",
				quote(e.From.Key.String()),
				quote(e.To.Key.String()), quote(e.Constraint))
		}
	}
	fmt.Fprintln(w, "}")
}
