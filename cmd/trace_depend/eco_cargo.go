package main

import (
	"fmt"
	"strings"

	"github.com/BurntSushi/toml"
)

var cargoParser = Parser{
	Ecosystem: "cargo",
	Norm: func(s string) string {
		return strings.ReplaceAll(lower(s), "_", "-")
	},
	Match: func(base string) bool { return base == "Cargo.toml" },
	Parse: parseCargo,
}

type cargoFile struct {
	Package struct {
		Name    string
		Version any
	}
	Dependencies      map[string]any
	DevDependencies   map[string]any `toml:"dev-dependencies"`
	BuildDependencies map[string]any `toml:"build-dependencies"`
}

type cargoLockPkg struct {
	Name         string
	Version      string
	Dependencies []string
}

type cargoLockFile struct {
	Package []cargoLockPkg
}

// cargoConstraint reads a Cargo value, which is a version string or a
// table with version, path, git, or workspace keys.
func cargoConstraint(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		switch {
		case x["version"] != nil:
			return fmt.Sprint(x["version"])
		case x["path"] != nil:
			return "path " + fmt.Sprint(x["path"])
		case x["git"] != nil:
			return "git " + fmt.Sprint(x["git"])
		case x["workspace"] != nil:
			return "workspace"
		}
	}
	return ""
}

func cargoDeps(tbl map[string]any, scope Scope) []Dep {
	var deps []Dep
	for _, name := range sortedKeys(tbl) {
		c := cargoConstraint(tbl[name])
		deps = append(deps, dep(name, c, scope))
	}
	return deps
}

func parseCargo(path string) (Manifest, error) {
	var f cargoFile
	if _, err := toml.DecodeFile(path, &f); err != nil {
		return Manifest{}, err
	}
	m := Manifest{Name: f.Package.Name}
	if v, ok := f.Package.Version.(string); ok {
		m.Version = v
	}
	build := cargoDeps(f.BuildDependencies, ScopeRuntime)
	dev := cargoDeps(f.DevDependencies, ScopeDev)
	m.Deps = cargoDeps(f.Dependencies, ScopeRuntime)
	m.Deps = append(append(m.Deps, build...), dev...)

	if lockPath, ok := siblingFile(path, "Cargo.lock"); ok {
		if err := readCargoLock(lockPath, &m); err != nil {
			return Manifest{}, err
		}
	}
	return m, nil
}

func readCargoLock(lockPath string, m *Manifest) error {
	var lf cargoLockFile
	if _, err := toml.DecodeFile(lockPath, &lf); err != nil {
		return err
	}
	m.LockPath = lockPath
	m.Locked = map[string]string{}
	for _, p := range lf.Package {
		if _, dup := m.Locked[p.Name]; !dup {
			m.Locked[p.Name] = p.Version
		}
		m.Lock = append(m.Lock, lockedCargo(p))
	}
	return nil
}

// lockedCargo converts one lock entry. Each dependency is written as
// "name", "name version", or "name version (source)".
func lockedCargo(p cargoLockPkg) LockedPkg {
	lp := LockedPkg{Name: p.Name, Version: p.Version}
	for _, s := range p.Dependencies {
		f := strings.Fields(s)
		if len(f) == 0 {
			continue
		}
		c := ""
		if len(f) > 1 {
			c = f[1]
		}
		lp.Deps = append(lp.Deps, dep(f[0], c, ScopeRuntime))
	}
	return lp
}
