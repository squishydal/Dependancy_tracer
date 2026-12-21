package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func edgeOf(t *testing.T, from *Node, to string) *Edge {
	t.Helper()
	for _, e := range from.Out {
		if e.To.Display == to {
			return e
		}
	}
	t.Fatalf("%s has no edge to %s", from.Display, to)
	return nil
}

// req is a runtime requirement on version 1.
func req(name string) Dep { return dep(name, "1", ScopeRuntime) }

// project builds the manifest of a local project.
func project(eco, name string, deps ...Dep) Manifest {
	return Manifest{
		Ecosystem: eco,
		Name:      name,
		Path:      "/" + name + "/manifest",
		Deps:      deps,
	}
}

func buildGraph(ms ...Manifest) *Graph {
	g := NewGraph()
	for _, m := range ms {
		g.Add(m)
	}
	return g
}

func mustFind(t *testing.T, g *Graph, name string) *Node {
	t.Helper()
	n, err := g.Find(name, "")
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func treeOf(g *Graph, root string, o Options) string {
	var out bytes.Buffer
	n, _ := g.Find(root, "")
	WriteTree(&out, n, o)
	return out.String()
}

// Two folders, where one requires a package the other declares.
func TestScanLinksProjectsAcrossFolders(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a/app/composer.json", `{
		"name": "acme/app",
		"require": {"acme/lib": "^2"}
	}`)
	writeFile(t, root, "b/lib/composer.json", `{
		"name": "acme/lib",
		"require": {"php": ">=8.2"}
	}`)

	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	g, errs := Scan([]string{a, b}, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	app := mustFind(t, g, "acme/app")
	lib := edgeOf(t, app, "acme/lib").To
	if !lib.Local() {
		t.Error("acme/lib is declared in folder b, so it is local")
	}
	if len(lib.In) != 1 || lib.In[0].From != app {
		t.Errorf("acme/lib should be used by acme/app, got %d edges",
			len(lib.In))
	}
}

func TestScanSkipsVendorHiddenAndExtra(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "real/package.json", `{"name":"real"}`)
	writeFile(t, root, "real/node_modules/d/package.json",
		`{"name":"n"}`)
	writeFile(t, root, "real/vendor/x/composer.json",
		`{"name":"v/x"}`)
	writeFile(t, root, ".git/package.json", `{"name":"hidden"}`)
	writeFile(t, root, "fixtures/package.json", `{"name":"extra"}`)

	g, _ := Scan([]string{root}, []string{"fixtures"})
	var names []string
	for _, n := range g.Nodes() {
		if n.Local() {
			names = append(names, n.Display)
		}
	}
	if len(names) != 1 || names[0] != "real" {
		t.Errorf("local projects = %v, want only [real]", names)
	}
}

func TestScanSameFolderTwiceCountsOnce(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json",
		`{"name":"once","dependencies":{"x":"1"}}`)
	g, _ := Scan([]string{root, root}, nil)
	n := mustFind(t, g, "once")
	if len(n.Manifests) != 1 || len(n.Out) != 1 {
		t.Errorf("manifests=%d edges=%d, want 1 and 1",
			len(n.Manifests), len(n.Out))
	}
}

func TestScanReportsBadManifestAndContinues(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "bad/package.json", "{oops")
	writeFile(t, root, "good/package.json", `{"name":"good"}`)
	g, errs := Scan([]string{root}, nil)
	if len(errs) != 1 {
		t.Errorf("got %d errors, want 1: %v", len(errs), errs)
	}
	mustFind(t, g, "good")
}

// Package a needs b ^3 and package c needs b ^1. Node installs a copy
// of b under c, so the lock file holds two versions of b.
const nestedLock = `{
	"lockfileVersion": 3,
	"packages": {
		"": {"name": "app"},
		"node_modules/a": {
			"version": "1.0.0",
			"dependencies": {"b": "^3"}
		},
		"node_modules/b": {"version": "3.1.0"},
		"node_modules/c": {
			"version": "2.0.0",
			"dependencies": {"b": "^1"}
		},
		"node_modules/c/node_modules/b": {"version": "1.5.0"}
	}
}`

func TestNPMLockResolvesNestedCopies(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "package.json",
		`{"name":"app","dependencies":{"a":"1","c":"2"}}`)
	writeFile(t, root, "package-lock.json", nestedLock)

	g, _ := Scan([]string{root}, nil)
	a, c := mustFind(t, g, "a"), mustFind(t, g, "c")
	if got := edgeOf(t, a, "b").Locked; got != "3.1.0" {
		t.Errorf("a resolves b to %q, want 3.1.0", got)
	}
	if got := edgeOf(t, c, "b").Locked; got != "1.5.0" {
		t.Errorf("c resolves b to %q, want its copy 1.5.0", got)
	}
	b := mustFind(t, g, "b")
	if v := strings.Join(b.VersionList(), ","); v != "1.5.0,3.1.0" {
		t.Errorf("b versions = %s, want both copies", v)
	}
}

// A lock entry without a version, such as a workspace link, must not
// add an empty version to the node.
func TestLockEntryWithoutVersionAddsNoEmptyVersion(t *testing.T) {
	m := project("npm", "app")
	m.Lock = []LockedPkg{{Name: "app"}, {Name: "linked"}}
	g := buildGraph(m)
	if n := mustFind(t, g, "linked"); len(n.Versions) != 0 {
		t.Errorf("versions = %v, want none", n.VersionList())
	}
}

// cycleGraph has root needing a and b, and a needing shared, which
// needs a again.
func cycleGraph() *Graph {
	lock := project("npm", "x")
	lock.LockPath = "/x/package-lock.json"
	lock.Lock = []LockedPkg{
		{Name: "a", Version: "1", Deps: []Dep{req("shared")}},
		{Name: "b", Version: "1", Deps: []Dep{req("shared")}},
		{Name: "shared", Version: "1", Deps: []Dep{req("a")}},
	}
	return buildGraph(project("npm", "root", req("a"), req("b")), lock)
}

func TestTreeMarksCycle(t *testing.T) {
	s := treeOf(cycleGraph(), "root", Options{})
	if !strings.Contains(s, "(cycle)") {
		t.Errorf("a -> shared -> a must be a cycle:\n%s", s)
	}
}

func TestTreeMarksRepeatedSubtree(t *testing.T) {
	s := treeOf(cycleGraph(), "root", Options{})
	if !strings.Contains(s, "(*)") {
		t.Errorf("a repeated subtree must be marked (*):\n%s", s)
	}
}

func TestTreeNoDevHidesDevEdges(t *testing.T) {
	m := project("npm", "root", req("prod"),
		dep("tooling", "1", ScopeDev))
	s := treeOf(buildGraph(m), "root", Options{NoDev: true})
	if strings.Contains(s, "tooling") || !strings.Contains(s, "prod") {
		t.Errorf("unexpected tree:\n%s", s)
	}
}

func TestTreeDepthLimit(t *testing.T) {
	m := project("npm", "r", req("a"))
	m.LockPath = "/r/package-lock.json"
	m.Lock = []LockedPkg{
		{Name: "a", Version: "1", Deps: []Dep{req("b")}},
		{Name: "b", Version: "1", Deps: []Dep{req("c")}},
	}
	s := treeOf(buildGraph(m), "r", Options{MaxDepth: 2})
	if !strings.Contains(s, "b ") || strings.Contains(s, "c 1") {
		t.Errorf("depth 2 must show b and hide c:\n%s", s)
	}
}

func findGraph() *Graph {
	return buildGraph(
		project("composer", "acme/core"),
		project("npm", "core"),
		project("cargo", "core"),
		project("go", "example.com/x/util"),
	)
}

func TestFindByTrailingPart(t *testing.T) {
	n, err := findGraph().Find("util", "")
	if err != nil || n.Ecosystem != "go" {
		t.Errorf("got %v, %v", n, err)
	}
}

func TestFindAmbiguousNameIsAnError(t *testing.T) {
	_, err := findGraph().Find("core", "")
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("want an ambiguous error, got %v", err)
	}
}

func TestFindExactNameBeatsTrailingPart(t *testing.T) {
	g := buildGraph(project("composer", "acme/core"),
		project("npm", "core"))
	n, err := g.Find("core", "")
	if err != nil || n.Ecosystem != "npm" {
		t.Errorf("got %v, %v", n, err)
	}
}

func TestFindEcosystemFilterAndPrefix(t *testing.T) {
	g := findGraph()
	for _, tc := range []struct{ query, eco, want string }{
		{"core", "npm", "npm:core"},
		{"core", "composer", "composer:acme/core"},
		{"composer:acme/core", "", "composer:acme/core"},
	} {
		n, err := g.Find(tc.query, tc.eco)
		if err != nil || n.Key.String() != tc.want {
			t.Errorf("Find(%q, %q) = %v, %v; want %s",
				tc.query, tc.eco, n, err, tc.want)
		}
	}
}

func TestFindMissingIsAnError(t *testing.T) {
	if _, err := findGraph().Find("missing", ""); err == nil {
		t.Error("want an error for a missing package")
	}
}

func TestPypiNamesAreNormalized(t *testing.T) {
	g := buildGraph(
		project("pypi", "app", req("Flask_Login")),
		project("pypi", "flask-login"),
	)
	app := mustFind(t, g, "app")
	if !edgeOf(t, app, "Flask_Login").To.Local() {
		t.Error("Flask_Login and flask-login are one PyPI package")
	}
}

func TestPathsFindsChainsAndRespectsLimit(t *testing.T) {
	m := project("npm", "r", req("a"), req("b"))
	m.LockPath = "/r/package-lock.json"
	m.Lock = []LockedPkg{
		{Name: "a", Version: "1", Deps: []Dep{req("t")}},
		{Name: "b", Version: "1", Deps: []Dep{req("t")}},
	}
	g := buildGraph(m)
	r, target := mustFind(t, g, "r"), mustFind(t, g, "t")
	for _, tc := range []struct {
		from, to *Node
		limit    int
		want     int
	}{
		{r, target, 10, 2},
		{r, target, 1, 1},
		{target, r, 10, 0},
	} {
		got := len(g.Paths(tc.from, tc.to, Options{}, tc.limit))
		if got != tc.want {
			t.Errorf("%s to %s, limit %d: %d paths, want %d",
				tc.from.Display, tc.to.Display, tc.limit, got, tc.want)
		}
	}
}

// lib declares tool as a dev requirement. A package manager installs
// that only when lib is the root project.
func devGraph() *Graph {
	return buildGraph(
		project("composer", "root", req("lib")),
		project("composer", "lib", dep("tool", "1", ScopeDev)),
	)
}

func TestDevRequirementOfDependencyIsNotFollowed(t *testing.T) {
	g := devGraph()
	if s := treeOf(g, "root", Options{}); strings.Contains(s, "tool") {
		t.Errorf("tool is not part of root's closure:\n%s", s)
	}
	root, tool := mustFind(t, g, "root"), mustFind(t, g, "tool")
	if got := len(g.Paths(root, tool, Options{}, 5)); got != 0 {
		t.Errorf("found %d paths from root to tool, want 0", got)
	}
}

func TestDevRequirementShowsWhenItsOwnerIsTheRoot(t *testing.T) {
	g := devGraph()
	if s := treeOf(g, "lib", Options{}); !strings.Contains(s, "tool") {
		t.Errorf("lib's own dev requirement must show:\n%s", s)
	}
	s := treeOf(g, "tool", Options{Reverse: true})
	if !strings.Contains(s, "lib") {
		t.Errorf("tool is required by lib, reverse tree:\n%s", s)
	}
}

func TestDevEdgeFromLockFileIsFollowed(t *testing.T) {
	m := project("npm", "root", dep("tooling", "1", ScopeDev))
	m.LockPath = "/root/package-lock.json"
	m.Lock = []LockedPkg{{
		Name:    "tooling",
		Version: "1",
		Deps:    []Dep{dep("inner", "1", ScopeDev)},
	}}
	s := treeOf(buildGraph(m), "root", Options{})
	if !strings.Contains(s, "inner") {
		t.Errorf("a dev package's requirements are installed:\n%s", s)
	}
}

// The longer path through a sorts first by name. A small limit must
// still return the direct path.
func TestPathsLimitKeepsTheShortest(t *testing.T) {
	m := project("npm", "r", req("t"), req("a"))
	m.LockPath = "/r/package-lock.json"
	m.Lock = []LockedPkg{
		{Name: "a", Version: "1", Deps: []Dep{req("t")}},
	}
	g := buildGraph(m)
	r, target := mustFind(t, g, "r"), mustFind(t, g, "t")
	paths := g.Paths(r, target, Options{}, 1)
	if len(paths) != 1 || len(paths[0]) != 1 {
		t.Errorf("want the one direct path, got %d paths: %v",
			len(paths), paths)
	}
}

func TestPathsDepthLimit(t *testing.T) {
	m := project("npm", "r", req("a"))
	m.LockPath = "/r/package-lock.json"
	m.Lock = []LockedPkg{
		{Name: "a", Version: "1", Deps: []Dep{req("b")}},
		{Name: "b", Version: "1", Deps: []Dep{req("t")}},
	}
	g := buildGraph(m)
	r, target := mustFind(t, g, "r"), mustFind(t, g, "t")
	short := g.Paths(r, target, Options{MaxDepth: 2}, 5)
	if len(short) != 0 {
		t.Errorf("depth 2 found %d paths of length 3", len(short))
	}
	long := g.Paths(r, target, Options{MaxDepth: 3}, 5)
	if len(long) != 1 {
		t.Errorf("depth 3 found %d paths, want 1", len(long))
	}
}

// runFixture writes three composer projects: app needs lib and, for
// development, devtool. lib needs deep. The lock of app adds locked.
func runFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "app/composer.json", `{
		"name": "acme/app",
		"require": {"acme/lib": "^2"},
		"require-dev": {"acme/devtool": "^1"}
	}`)
	writeFile(t, root, "app/composer.lock", `{"packages": [{
		"name": "acme/lib", "version": "2.0.0",
		"require": {"acme/locked": "^3"}
	}]}`)
	writeFile(t, root, "lib/composer.json", `{
		"name": "acme/lib",
		"require": {"acme/deep": "^4"}
	}`)
	return root
}

type runCase struct {
	args []string
	code int
	out  string
	// not must be absent from stdout, unless empty.
	not string
}

// checkRun runs each case, with ROOT standing for root.
func checkRun(t *testing.T, root string, cases []runCase) {
	t.Helper()
	for _, tc := range cases {
		args := append([]string(nil), tc.args...)
		for i, a := range args {
			args[i] = strings.Replace(a, "ROOT", root, 1)
		}
		var out, errb bytes.Buffer
		code := Run(args, &out, &errb)
		got := out.String()
		if code != tc.code || !strings.Contains(got, tc.out) ||
			(tc.not != "" && strings.Contains(got, tc.not)) {
			t.Errorf("%v: code=%d out=%q err=%q, "+
				"want code %d with %q without %q", tc.args,
				code, got, errb.String(), tc.code, tc.out, tc.not)
		}
	}
}

func TestRunCommands(t *testing.T) {
	checkRun(t, runFixture(t), []runCase{
		{args: []string{"tree", "app", "ROOT"}, out: "acme/devtool"},
		{args: []string{"tree", "lib", "-r", "ROOT"}, out: "acme/app"},
		{args: []string{"why", "app", "lib", "ROOT"},
			out: "acme/app -> acme/lib ^2"},
		{args: []string{"why", "lib", "app", "ROOT"}, code: 1,
			out: "does not depend on"},
		{args: []string{"list", "ROOT"}, out: "acme/lib"},
		{args: []string{"html", "ROOT"}, out: "<svg",
			not: "acme/locked"},
		{args: []string{"dot", "ROOT"},
			out: `"composer:acme/app" -> "composer:acme/lib"`},
		{args: []string{"tree", "nope", "ROOT"}, code: 1},
		{args: []string{"why", "app"}, code: 2},
		{args: []string{"bogus"}, code: 2},
		{args: []string{}, code: 2},
		{args: []string{"help"}},
		{args: []string{"version"}, out: "version"},
	})
}

func TestRunShortFlagsWorkAnywhere(t *testing.T) {
	checkRun(t, runFixture(t), []runCase{
		{args: []string{"tree", "app", "ROOT", "-p"},
			out: "acme/lib", not: "acme/devtool"},
		{args: []string{"tree", "-p", "app", "ROOT"},
			out: "acme/lib", not: "acme/devtool"},
		{args: []string{"tree", "app", "ROOT"}, out: "acme/deep"},
		{args: []string{"tree", "app", "-d", "1", "ROOT"},
			out: "acme/lib", not: "acme/deep"},
		{args: []string{"why", "app", "deep", "ROOT", "-d", "1"},
			code: 1, out: "does not depend on"},
		{args: []string{"html", "ROOT", "-l"}, out: "acme/locked"},
	})
}

func TestRunRejectsOldFlags(t *testing.T) {
	checkRun(t, runFixture(t), []runCase{
		{args: []string{"tree", "-n", "app", "ROOT"}, code: 2},
		{args: []string{"why", "-from", "app", "-to", "lib"}, code: 2},
		{args: []string{"tree", "app", "ROOT", "-nodev"}, code: 2},
		{args: []string{"tree", "app", "ROOT", "-depth", "1"}, code: 2},
		{args: []string{"html", "ROOT", "-lock"}, code: 2},
	})
}

// chdir moves into dir until the test ends.
func chdir(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
}

func TestRunTreeWithoutNameUsesThisFolder(t *testing.T) {
	root := runFixture(t)
	writeFile(t, root, "two/composer.json", `{"name": "acme/two"}`)
	writeFile(t, root, "two/package.json", `{"name": "two"}`)

	chdir(t, filepath.Join(root, "app"))
	checkRun(t, root, []runCase{
		{args: []string{"tree"}, out: "acme/app"},
		{args: []string{"tree", "-p"},
			out: "acme/lib", not: "acme/devtool"},
	})

	// no manifest directly here, only in the folders below
	chdir(t, root)
	checkRun(t, root, []runCase{{args: []string{"tree"}, code: 1}})

	chdir(t, filepath.Join(root, "two"))
	checkRun(t, root, []runCase{
		{args: []string{"tree"}, code: 1},
		{args: []string{"tree", "-e", "npm"}, out: "two"},
	})
}

// pageData pulls the JSON out of the script tag of a page.
func pageData(t *testing.T, page string) vizData {
	t.Helper()
	const open = `<script id="data" type="application/json">`
	i := strings.Index(page, open)
	if i < 0 {
		t.Fatal("page has no data script")
	}
	rest := page[i+len(open):]
	j := strings.Index(rest, "</script>")
	if j < 0 {
		t.Fatal("data script is not closed")
	}
	var d vizData
	if err := json.Unmarshal([]byte(rest[:j]), &d); err != nil {
		t.Fatalf("data is not JSON: %v", err)
	}
	return d
}

func htmlOf(t *testing.T, g *Graph, o Options, lock bool) string {
	t.Helper()
	var out bytes.Buffer
	if err := g.WriteHTML(&out, o, lock); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestHTMLCarriesEveryLink(t *testing.T) {
	g := buildGraph(
		project("composer", "app", req("lib")),
		project("composer", "lib", req("php-ext")),
	)
	page := htmlOf(t, g, Options{}, false)
	d := pageData(t, page)
	if len(d.Nodes) != 3 || len(d.Edges) != 2 {
		t.Errorf("got %d nodes and %d edges, want 3 and 2",
			len(d.Nodes), len(d.Edges))
	}
	if strings.Contains(page, "__DATA__") {
		t.Error("the data placeholder was not replaced")
	}
}

// Names come from files other people wrote. One must not be able to
// close the script tag.
func TestHTMLEscapesNamesInTheDataTag(t *testing.T) {
	evil := `x</script><img src=x onerror=alert(1)>`
	g := buildGraph(project("npm", "app", req(evil)))
	page := htmlOf(t, g, Options{}, false)
	if strings.Contains(page, evil) {
		t.Error("a raw </script> from a name reached the page")
	}
	d := pageData(t, page)
	found := false
	for _, n := range d.Nodes {
		found = found || n.Label == evil
	}
	if !found {
		t.Error("the name must survive the round trip as data")
	}
}

func TestHTMLLeavesOutLockEdgesUnlessAsked(t *testing.T) {
	m := project("npm", "app", req("a"))
	m.LockPath = "/app/package-lock.json"
	m.Lock = []LockedPkg{
		{Name: "a", Version: "1", Deps: []Dep{req("deep")}},
	}
	g := buildGraph(m)
	short := pageData(t, htmlOf(t, g, Options{}, false))
	full := pageData(t, htmlOf(t, g, Options{}, true))
	if len(short.Edges) != 1 || len(full.Edges) != 2 {
		t.Errorf("edges without -lock %d, with -lock %d; want 1, 2",
			len(short.Edges), len(full.Edges))
	}
}

func TestHTMLNoDevDropsDevEdges(t *testing.T) {
	g := buildGraph(project("npm", "app", req("prod"),
		dep("tooling", "1", ScopeDev)))
	d := pageData(t, htmlOf(t, g, Options{NoDev: true}, false))
	if len(d.Edges) != 1 || d.Edges[0].To != "npm:prod" {
		t.Errorf("edges = %+v, want only the prod link", d.Edges)
	}
}

// testdata/shop holds five Go modules. Four need each other and
// lonely needs only external packages.
func TestShopFixtureHasOneUnlinkedProject(t *testing.T) {
	g, errs := Scan([]string{"../../testdata/shop"}, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	d := pageData(t, htmlOf(t, g, Options{}, false))

	links := map[string][]string{}
	locals := map[string]bool{}
	for _, n := range d.Nodes {
		locals[n.ID] = n.Local
	}
	for _, e := range d.Edges {
		if locals[e.From] && locals[e.To] {
			links[e.From] = append(links[e.From], e.To)
			links[e.To] = append(links[e.To], e.From)
		}
	}
	const p = "go:example.com/shop/"
	for _, name := range []string{"web", "api", "core", "util"} {
		if len(links[p+name]) == 0 {
			t.Errorf("%s should link to another project", name)
		}
	}
	if got := links[p+"lonely"]; len(got) != 0 {
		t.Errorf("lonely links to %v, want no project", got)
	}
	if len(d.Edges) != 10 {
		t.Errorf("got %d edges, want 10", len(d.Edges))
	}
}
