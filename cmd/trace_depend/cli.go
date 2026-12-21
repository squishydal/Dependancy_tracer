package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"go.bfi.io/yourorg/trace_depend"
)

const usage = `trace_depend reads dependency manifests of many
languages and shows who depends on whom, across one or more
folders.

Usage:
	trace_depend list [flags] [dir...]
	trace_depend tree [flags] -n NAME [dir...]
	trace_depend why  [flags] -from NAME -to NAME [dir...]
	trace_depend dot  [flags] [dir...]
	trace_depend html [flags] [dir...] > graph.html
	trace_depend version

Without a dir, the current folder is scanned.

Flags for every command:
	-skip a,b   extra folder names to skip
	-nodev      hide dev dependencies
	-e ECO      limit name lookup to one ecosystem

Flags for tree:
	-n NAME     package to trace; "zapcore" matches "bfitech/zapcore"
	-r          show who depends on NAME instead
	-depth N    stop after N levels

Flags for html:
	-lock       also draw links read from lock files, which can be
	            thousands of packages

Flags for why:
	-max N      print at most N paths, shortest first, 10 if unset
	-depth N    longest path to look for, 12 if unset

Supported manifests: %s.
`

// request holds the flags of one command line.
type request struct {
	skip, eco, name, from, to string
	nodev, reverse, lock      bool
	depth, max                int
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

// command is one subcommand. Its flags are optional.
type command struct {
	flags func(fs *flag.FlagSet, r *request)
	run   func(r *request, g *Graph, s streams) int
}

var commands = map[string]command{
	"list": {run: runList},
	"dot":  {run: runDot},
	"html": {flags: htmlFlags, run: runHTML},
	"tree": {flags: treeFlags, run: runTree},
	"why":  {flags: whyFlags, run: runWhy},
}

func htmlFlags(fs *flag.FlagSet, r *request) {
	fs.BoolVar(&r.lock, "lock", false, "include lock file links")
}

func treeFlags(fs *flag.FlagSet, r *request) {
	fs.StringVar(&r.name, "n", "", "package to trace")
	fs.BoolVar(&r.reverse, "r", false, "show dependents")
	fs.IntVar(&r.depth, "depth", 0, "stop after N levels")
}

func whyFlags(fs *flag.FlagSet, r *request) {
	fs.StringVar(&r.from, "from", "", "start package")
	fs.StringVar(&r.to, "to", "", "target package")
	fs.IntVar(&r.max, "max", 10, "maximum number of paths")
	fs.IntVar(&r.depth, "depth", 0, "longest path, 12 if unset")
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
	if r.name == "" {
		fmt.Fprintln(s.err, "tree needs -n NAME")
		return 2
	}
	n, ok := s.find(g, r.name, r.eco)
	if !ok {
		return 1
	}
	WriteTree(s.out, n, r.options())
	return 0
}

func runWhy(r *request, g *Graph, s streams) int {
	if r.from == "" || r.to == "" {
		fmt.Fprintln(s.err, "why needs -from NAME and -to NAME")
		return 2
	}
	a, ok := s.find(g, r.from, r.eco)
	if !ok {
		return 1
	}
	b, ok := s.find(g, r.to, r.eco)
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
			"unknown command %q, try: trace_depend help\n", args[0])
		return 2
	}

	var r request
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&r.skip, "skip", "", "extra folder names to skip")
	fs.BoolVar(&r.nodev, "nodev", false, "hide dev dependencies")
	fs.StringVar(&r.eco, "e", "", "limit name lookup to one ecosystem")
	if cmd.flags != nil {
		cmd.flags(fs, &r)
	}
	if fs.Parse(args[1:]) != nil {
		return 2
	}
	roots := fs.Args()
	if len(roots) == 0 {
		roots = []string{"."}
	}
	var extra []string
	if r.skip != "" {
		extra = strings.Split(r.skip, ",")
	}
	g, errs := Scan(roots, extra)
	for _, err := range errs {
		fmt.Fprintln(stderr, "warn:", err)
	}
	return cmd.run(&r, g, streams{stdout, stderr})
}
