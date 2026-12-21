package main

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

var requirementsParser = Parser{
	Ecosystem: "pypi",
	Norm:      pypiName,
	Match: func(base string) bool {
		ok, _ := path.Match("requirements*.txt", base)
		return ok
	},
	Parse: parseRequirements,
}

var pyprojectParser = Parser{
	Ecosystem: "pypi",
	Norm:      pypiName,
	Match: func(base string) bool {
		return base == "pyproject.toml"
	},
	Parse: parsePyproject,
}

var pypiSeparators = regexp.MustCompile(`[-_.]+`)

// pypiName applies PEP 503. Case does not matter, and neither do
// hyphens, underscores, or dots.
func pypiName(s string) string {
	return pypiSeparators.ReplaceAllString(strings.ToLower(s), "-")
}

var pep508 = regexp.MustCompile(
	`^\s*([A-Za-z0-9][A-Za-z0-9._-]*)\s*(?:\[[^\]]*\])?\s*([^;#]*)`)

// parsePEP508 splits "requests[socks] >=2.0 ; python_version>'3'"
// into a name and a constraint.
func parsePEP508(s string, scope Scope) (Dep, bool) {
	g := pep508.FindStringSubmatch(s)
	if g == nil {
		return Dep{}, false
	}
	c := strings.Trim(strings.TrimSpace(g[2]), "()")
	return dep(g[1], c, scope), true
}

// pep508Deps parses a list of requirement strings.
func pep508Deps(lines []string, scope Scope) []Dep {
	var deps []Dep
	for _, s := range lines {
		if d, ok := parsePEP508(s, scope); ok {
			deps = append(deps, d)
		}
	}
	return deps
}

// isCommentOrOption skips blank lines, comments, and pip options
// such as -r other.txt.
func isCommentOrOption(line string) bool {
	return line == "" || strings.HasPrefix(line, "#") ||
		strings.HasPrefix(line, "-")
}

func parseRequirements(p string) (Manifest, error) {
	data, err := readFile(p)
	if err != nil {
		return Manifest{}, err
	}
	scope := ScopeRuntime
	base := path.Base(strings.ReplaceAll(p, `\`, "/"))
	if strings.Contains(base, "dev") || strings.Contains(base, "test") {
		scope = ScopeDev
	}
	var m Manifest
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if isCommentOrOption(line) {
			continue
		}
		if d, ok := parsePEP508(line, scope); ok {
			m.Deps = append(m.Deps, d)
		}
	}
	return m, nil
}

type poetryGroup struct {
	Dependencies map[string]any
}

type pyprojectFile struct {
	Project struct {
		Name         string
		Version      string
		Dependencies []string
		Optional     map[string][]string `toml:"optional-dependencies"`
	}
	Tool struct {
		Poetry struct {
			Name            string
			Version         string
			Dependencies    map[string]any
			DevDependencies map[string]any `toml:"dev-dependencies"`
			Group           map[string]poetryGroup
		}
	}
}

// poetryConstraint reads a Poetry value, which is either a version
// string or a table with a version, git, or path key.
func poetryConstraint(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		for _, key := range []string{"version", "git", "path"} {
			if s, ok := x[key].(string); ok {
				return s
			}
		}
		return ""
	}
	return fmt.Sprint(v)
}

func poetryDeps(tbl map[string]any, scope Scope) []Dep {
	var deps []Dep
	for _, name := range sortedKeys(tbl) {
		s := scope
		if name == "python" {
			s = ScopePlatform
		}
		deps = append(deps, dep(name, poetryConstraint(tbl[name]), s))
	}
	return deps
}

func parsePyproject(p string) (Manifest, error) {
	var f pyprojectFile
	if _, err := toml.DecodeFile(p, &f); err != nil {
		return Manifest{}, err
	}
	proj, poetry := f.Project, f.Tool.Poetry
	m := Manifest{Name: proj.Name, Version: proj.Version}
	if m.Name == "" {
		m.Name, m.Version = poetry.Name, poetry.Version
	}
	m.Deps = pep508Deps(proj.Dependencies, ScopeRuntime)
	for _, k := range sortedKeys(proj.Optional) {
		extra := pep508Deps(proj.Optional[k], ScopeOptional)
		m.Deps = append(m.Deps, extra...)
	}
	run := poetryDeps(poetry.Dependencies, ScopeRuntime)
	dev := poetryDeps(poetry.DevDependencies, ScopeDev)
	m.Deps = append(append(m.Deps, run...), dev...)
	for _, k := range sortedKeys(poetry.Group) {
		g := poetryDeps(poetry.Group[k].Dependencies, ScopeDev)
		m.Deps = append(m.Deps, g...)
	}
	return m, nil
}
