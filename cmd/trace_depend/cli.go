package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"go.bfi.io/yourorg/trace_depend"
)

const usage = `trace_depend reads dependency manifests of many
languages and shows who depends on whom, across one or more
folders.

Usage:
	trcd list [dir...]
	trcd tree [NAME [dir...]]
	trcd why  FROM TO [dir...]
	trcd dot  [dir...]
	trcd html [dir...] > graph.html
	trcd version

Without a dir, the current folder is scanned. Flags can go anywhere.
"zapcore" matches "bfitech/zapcore". tree without NAME shows the
project in the current folder.

Flags for every command:
	-p          production only, hide dev dependencies
	-e ECO      limit name lookup to one ecosystem
	-skip a,b   extra folder names to skip

Flags for tree:
	-r          show who needs NAME instead
	-d N        stop after N levels

Flags for why:
	-d N        longest path to look for, 12 if unset
	-max N      print at most N paths, shortest first, 10 if unset

Flags for html:
	-l          also draw links read from lock files, which can be
	            thousands of packages

Supported manifests: %s.
`

// request holds the names and flags of one command line.
type request struct {
	skip, eco            string
	names                []string
	nodev, reverse, lock bool
	depth, max           int
}

func (r *request) options() Options {
	return Options{
		Reverse:  r.reverse,
		MaxDepth: r.depth,
		NoDev:    r.nodev,
	}
}

// streams are the two outputs of a command.
type streams struct {
	out, err io.Writer
}

// find resolves a name and reports the failure on stderr.
func (s streams) find(g *Graph, query, eco string) (*Node, bool) {
	n, err := g.Find(query, eco)
	if err != nil {
		fmt.Fprintln(s.err, "error:", err)
	}
	return n, err == nil
}

// here returns the project whose manifest sits in the current folder.
func (s streams) here(g *Graph, eco string) (*Node, bool) {
	dir, err := filepath.Abs(".")
	var n *Node
	if err == nil {
		hits := g.match(eco, func(n *Node) bool {
			for _, m := range n.Manifests {
				if filepath.Dir(m) == dir {
					return true
				}
			}
			return false
		})
		if len(hits) == 0 {
			err = fmt.Errorf("no project in this folder, " +
				"name one: trcd tree NAME")
		} else {
			n, err = onlyOne(".", hits)
		}
	}
	if err != nil {
		fmt.Fprintln(s.err, "error:", err)
	}
	return n, err == nil
}

// command is one subcommand. Its flags are optional.
type command struct {
	// names are the package names that come before the folders.
	names []string
	// here allows leaving the names out, which means the project in
	// the current folder.
	here  bool
	flags func(fs *flag.FlagSet, r *request)
	run   func(r *request, g *Graph, s streams) int
}

var commands = map[string]command{
	"list": {run: runList},
	"dot":  {run: runDot},
	"html": {flags: htmlFlags, run: runHTML},
	"tree": {names: []string{"NAME"}, here: true,
		flags: treeFlags, run: runTree},
	"why": {names: []string{"FROM", "TO"},
		flags: whyFlags, run: runWhy},
}

func htmlFlags(fs *flag.FlagSet, r *request) {
	fs.BoolVar(&r.lock, "l", false, "include lock file links")
}

func treeFlags(fs *flag.FlagSet, r *request) {
	fs.BoolVar(&r.reverse, "r", false, "show who needs NAME")
	fs.IntVar(&r.depth, "d", 0, "stop after N levels")
}

func whyFlags(fs *flag.FlagSet, r *request) {
	fs.IntVar(&r.max, "max", 10, "maximum number of paths")
	fs.IntVar(&r.depth, "d", 0, "longest path, 12 if unset")
}

func runList(r *request, g *Graph, s streams) int {
	g.WriteList(s.out, r.options())
	return 0
}

func runDot(r *request, g *Graph, s streams) int {
	g.WriteDOT(s.out, r.options())
	return 0
}

func runHTML(r *request, g *Graph, s streams) int {
	if err := g.WriteHTML(s.out, r.options(), r.lock); err != nil {
		fmt.Fprintln(s.err, "error:", err)
		return 1
	}
	return 0
}

func runTree(r *request, g *Graph, s streams) int {
	var n *Node
	var ok bool
	if len(r.names) == 0 {
		n, ok = s.here(g, r.eco)
	} else {
		n, ok = s.find(g, r.names[0], r.eco)
	}
	if !ok {
		return 1
	}
	WriteTree(s.out, n, r.options())
	return 0
}

func runWhy(r *request, g *Graph, s streams) int {
	a, ok := s.find(g, r.names[0], r.eco)
	if !ok {
		return 1
	}
	b, ok := s.find(g, r.names[1], r.eco)
	if !ok {
		return 1
	}
	paths := g.Paths(a, b, r.options(), r.max)
	if len(paths) == 0 {
		fmt.Fprintf(s.out, "%s does not depend on %s\n",
			a.Display, b.Display)
		return 1
	}
	for _, p := range paths {
		WritePath(s.out, a, p)
	}
	return 0
}

func printUsage(w io.Writer) {
	var names []string
	seen := map[string]bool{}
	for _, p := range Parsers {
		if !seen[p.Ecosystem] {
			seen[p.Ecosystem] = true
			names = append(names, p.Ecosystem)
		}
	}
	fmt.Fprintf(w, usage, strings.Join(names, ", "))
}

// parseAnywhere parses flags that come before, between, or after the
// other arguments, and returns those arguments. The flag package on
// its own stops at the first one. "--" ends the flags.
func parseAnywhere(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		left := fs.Args()
		used := len(args) - len(left)
		if len(left) == 0 || used > 0 && args[used-1] == "--" {
			return append(rest, left...), nil
		}
		rest, args = append(rest, left[0]), left[1:]
	}
}

// parse reads the flags and names of one subcommand. It returns the
// request and the folders to scan.
func (c command) parse(
	name string, args []string, stderr io.Writer,
) (*request, []string, error) {
	var r request
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&r.skip, "skip", "", "extra folder names to skip")
	fs.BoolVar(&r.nodev, "p", false, "production only")
	fs.StringVar(&r.eco, "e", "", "limit name lookup to one ecosystem")
	if c.flags != nil {
		c.flags(fs, &r)
	}
	roots, err := parseAnywhere(fs, args)
	if err != nil {
		return nil, nil, err
	}
	switch n := len(c.names); {
	case len(roots) >= n:
		r.names, roots = roots[:n], roots[n:]
	case c.here && len(roots) == 0:
	default:
		err = fmt.Errorf("%s needs: trcd %s %s [dir...]",
			name, name, strings.Join(c.names, " "))
		fmt.Fprintln(stderr, err)
		return nil, nil, err
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	return &r, roots, nil
}

// Run executes one command line and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "-h", "-help", "help":
		printUsage(stderr)
		return 0
	case "version", "-v":
		fmt.Fprintf(stdout, "trace_depend version: %s, revision: %s\n",
			trace_depend.Version, trace_depend.Revision)
		return 0
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(stderr,
			"unknown command %q, try: trcd help\n", args[0])
		return 2
	}

	r, roots, err := cmd.parse(args[0], args[1:], stderr)
	if err != nil {
		return 2
	}
	var extra []string
	if r.skip != "" {
		extra = strings.Split(r.skip, ",")
	}
	g, errs := Scan(roots, extra)
	for _, err := range errs {
		fmt.Fprintln(stderr, "warn:", err)
	}
	return cmd.run(r, g, streams{stdout, stderr})
}
