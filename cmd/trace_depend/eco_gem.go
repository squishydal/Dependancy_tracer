package main

import (
	"regexp"
	"strings"
)

var gemParser = Parser{
	Ecosystem: "gem",
	Norm:      identity,
	Match:     func(base string) bool { return base == "Gemfile" },
	Parse:     parseGemfile,
}

var (
	gemLine = regexp.MustCompile(
		`^\s*gem\s+['"]([^'"]+)['"]\s*(.*)$`)
	gemQuoted = regexp.MustCompile(
		`['"]([~<>=!]+\s*[^'"]+)['"]`)
	gemGroup = regexp.MustCompile(`^\s*group\s+(.*)\s+do\s*$`)
)

// gemReader tracks which "do" blocks are open, so a gem inside
// "group :development do" is a dev dependency.
type gemReader struct {
	stack []bool // one entry per open block, true if dev
	dev   int
	deps  []Dep
}

func (r *gemReader) push(dev bool) {
	r.stack = append(r.stack, dev)
	if dev {
		r.dev++
	}
}

func (r *gemReader) pop() {
	n := len(r.stack)
	if n == 0 {
		return
	}
	if r.stack[n-1] {
		r.dev--
	}
	r.stack = r.stack[:n-1]
}

func isDevGroup(line string) bool {
	return strings.Contains(line, ":development") ||
		strings.Contains(line, ":test")
}

// opensBlock reports whether a line starts something that a later
// "end" closes. Every such line needs a stack entry, or the end of
// an if would close a group.
func opensBlock(line string) bool {
	return strings.HasSuffix(line, " do") || line == "do" ||
		strings.HasPrefix(line, "if ") ||
		strings.HasPrefix(line, "unless ") ||
		strings.HasPrefix(line, "case ")
}

func (r *gemReader) block(line string) {
	switch {
	case line == "end":
		r.pop()
	case gemGroup.MatchString(line):
		r.push(isDevGroup(line))
	case opensBlock(line):
		r.push(false)
	}
}

func (r *gemReader) gem(line string) {
	g := gemLine.FindStringSubmatch(line)
	if g == nil {
		return
	}
	var cs []string
	for _, q := range gemQuoted.FindAllStringSubmatch(g[2], -1) {
		cs = append(cs, q[1])
	}
	scope := ScopeRuntime
	if r.dev > 0 || isDevGroup(g[2]) {
		scope = ScopeDev
	}
	c := strings.Join(cs, ", ")
	r.deps = append(r.deps, dep(g[1], c, scope))
}

// parseGemfile reads gem lines. Gemfile names no project, so the
// scanner uses the folder name.
func parseGemfile(path string) (Manifest, error) {
	data, err := readFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var r gemReader
	for _, line := range strings.Split(string(data), "\n") {
		r.block(strings.TrimSpace(line))
		r.gem(line)
	}
	return Manifest{Deps: r.deps}, nil
}
