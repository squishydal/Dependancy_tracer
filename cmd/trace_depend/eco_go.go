package main

import "strings"

var goParser = Parser{
	Ecosystem: "go",
	Norm:      identity,
	Match:     func(base string) bool { return base == "go.mod" },
	Parse:     parseGoMod,
}

// goModReader carries what the line reader needs between lines.
type goModReader struct {
	m         Manifest
	inRequire bool
}

func (r *goModReader) require(spec string, scope Scope) {
	f := strings.Fields(spec)
	if len(f) >= 2 {
		r.m.Deps = append(r.m.Deps, dep(f[0], f[1], scope))
	}
}

func (r *goModReader) line(raw string) {
	scope := ScopeRuntime
	if strings.Contains(raw, "// indirect") {
		scope = ScopeIndirect
	}
	if i := strings.Index(raw, "//"); i >= 0 {
		raw = raw[:i]
	}
	line := strings.TrimSpace(raw)
	switch {
	case line == ")":
		r.inRequire = false
	case strings.HasPrefix(line, "module "):
		name := strings.TrimSpace(line[len("module "):])
		r.m.Name = strings.Trim(name, `"`)
	case line == "require (":
		r.inRequire = true
	case strings.HasPrefix(line, "require "):
		r.require(line[len("require "):], scope)
	case r.inRequire:
		r.require(line, scope)
	}
}

// parseGoMod reads module and require lines. Go has no separate lock
// file, so each version in go.mod is the resolved one.
func parseGoMod(path string) (Manifest, error) {
	data, err := readFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var r goModReader
	for _, line := range strings.Split(string(data), "\n") {
		r.line(line)
	}
	return r.m, nil
}
