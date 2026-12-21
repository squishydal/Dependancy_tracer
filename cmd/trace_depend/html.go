package main

import (
	_ "embed"
	"encoding/json"
	"io"
	"strings"
)

//go:embed page.html
var pageHTML string

// vizNode and vizEdge are the shapes the page reads. Field names are
// the JSON keys used in page.html.
type vizNode struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Eco      string   `json:"eco"`
	Local    bool     `json:"local"`
	Versions []string `json:"versions"`
	Folders  []string `json:"folders"`
}

type vizEdge struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Constraint string `json:"constraint"`
	Scope      string `json:"scope"`
	Locked     string `json:"locked"`
	Source     string `json:"source"`
	Lock       bool   `json:"lock"`
}

type vizData struct {
	Nodes []vizNode `json:"nodes"`
	Edges []vizEdge `json:"edges"`
}

// keepEdge decides which links the page shows. Edges read from lock
// files are left out unless asked for, because they list every
// installed package and make the projects hard to see.
func keepEdge(e *Edge, o Options, lock bool) bool {
	if e.Lock && !lock {
		return false
	}
	return !(o.NoDev && e.Scope == ScopeDev)
}

// viz selects what the page draws: every local project, plus any
// package that a kept edge touches.
func (g *Graph) viz(o Options, lock bool) vizData {
	d := vizData{Nodes: []vizNode{}, Edges: []vizEdge{}}
	used := map[*Node]bool{}
	for _, n := range g.Nodes() {
		for _, e := range n.Out {
			if !keepEdge(e, o, lock) {
				continue
			}
			d.Edges = append(d.Edges, vizEdge{
				From:       e.From.Key.String(),
				To:         e.To.Key.String(),
				Constraint: e.Constraint,
				Scope:      string(e.Scope),
				Locked:     e.Locked,
				Source:     e.Source,
				Lock:       e.Lock,
			})
			used[e.From], used[e.To] = true, true
		}
	}
	for _, n := range g.Nodes() {
		if n.Local() || used[n] {
			d.Nodes = append(d.Nodes, vizNode{
				ID:       n.Key.String(),
				Label:    n.Display,
				Eco:      n.Ecosystem,
				Local:    n.Local(),
				Versions: n.VersionList(),
				Folders:  append([]string{}, n.Manifests...),
			})
		}
	}
	return d
}

// WriteHTML prints one self-contained page. The data goes in as JSON
// inside a script tag. encoding/json escapes < > and &, so a package
// name cannot close the tag.
func (g *Graph) WriteHTML(w io.Writer, o Options, lock bool) error {
	b, err := json.Marshal(g.viz(o, lock))
	if err != nil {
		return err
	}
	page := strings.Replace(pageHTML, "__DATA__", string(b), 1)
	_, err = io.WriteString(w, page)
	return err
}
