package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Scope tells why a manifest asks for a dependency.
type Scope string

// The scopes a requirement can have.
const (
	ScopeRuntime  Scope = "runtime"
	ScopeDev      Scope = "dev"
	ScopeOptional Scope = "optional"
	ScopePeer     Scope = "peer"
	// ScopeIndirect marks a requirement that go.mod lists but the
	// module does not import itself.
	ScopeIndirect Scope = "indirect"
	// ScopePlatform marks a requirement on the runtime, such as php,
	// ext-curl, or python.
	ScopePlatform Scope = "platform"
)

// Dep is one requirement line of a manifest or a lock entry.
type Dep struct {
	Name       string
	Constraint string
	Scope      Scope
	// Resolved is the version this requirement resolves to, when the
	// lock file says so per requirement. It wins over the project-wide
	// version of the same name.
	Resolved string
}

// LockedPkg is one resolved package from a lock file, with the
// requirements it declares itself.
type LockedPkg struct {
	Name    string
	Version string
	Deps    []Dep
}

// Manifest is everything one parser reads for one project. Name is
// empty when the file names no project.
type Manifest struct {
	Ecosystem string
	Name      string
	Version   string
	Path      string
	Deps      []Dep
	// Locked maps a package name to its resolved version.
	Locked map[string]string
	// Lock holds the transitive entries of a sibling lock file.
	Lock     []LockedPkg
	LockPath string
}

// Parser describes how to read one manifest format. Adding a language
// means adding one Parser to the Parsers table.
type Parser struct {
	Ecosystem string
	// Norm makes two spellings of one package name equal.
	Norm  func(name string) string
	Match func(base string) bool
	Parse func(path string) (Manifest, error)
}

// Parsers is the registry. Order does not matter.
var Parsers = []Parser{
	goParser,
	npmParser,
	composerParser,
	requirementsParser,
	pyprojectParser,
	cargoParser,
	gemParser,
	mavenParser,
	nugetParser,
}

func normFor(ecosystem string) func(string) string {
	for _, p := range Parsers {
		if p.Ecosystem == ecosystem {
			return p.Norm
		}
	}
	return identity
}

func identity(s string) string { return s }

// sortedKeys returns the keys of a map in sorted order, so output
// does not depend on map iteration order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func lower(s string) string { return strings.ToLower(s) }

func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

// siblingFile returns the path of name next to path if it exists.
func siblingFile(path, name string) (string, bool) {
	p := filepath.Join(filepath.Dir(path), name)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

// dep builds a Dep for a manifest line, which never knows its
// resolved version.
func dep(name, constraint string, scope Scope) Dep {
	return Dep{Name: name, Constraint: constraint, Scope: scope}
}
