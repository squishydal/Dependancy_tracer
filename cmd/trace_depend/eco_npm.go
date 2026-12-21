package main

import (
	"encoding/json"
	"sort"
	"strings"
)

var npmParser = Parser{
	Ecosystem: "npm",
	Norm:      lower,
	Match:     func(base string) bool { return base == "package.json" },
	Parse:     parseNPM,
}

type packageJSON struct {
	Name                 string
	Version              string
	Dependencies         map[string]string
	DevDependencies      map[string]string
	PeerDependencies     map[string]string
	OptionalDependencies map[string]string
}

type npmLockPkg struct {
	Version              string
	Dev                  bool
	Dependencies         map[string]string
	PeerDependencies     map[string]string
	OptionalDependencies map[string]string
}

type npmLockFile struct {
	Packages map[string]npmLockPkg
}

// sortedDeps turns a name to constraint map into a stable list.
func sortedDeps(m map[string]string, scope func(string) Scope) []Dep {
	deps := make([]Dep, 0, len(m))
	for name, c := range m {
		deps = append(deps, dep(name, c, scope(name)))
	}
	sort.Slice(deps, func(i, j int) bool {
		return deps[i].Name < deps[j].Name
	})
	return deps
}

func fixedScope(s Scope) func(string) Scope {
	return func(string) Scope { return s }
}

// addDeps appends the requirements of one npm section.
func addDeps(dst []Dep, src map[string]string, s Scope) []Dep {
	return append(dst, sortedDeps(src, fixedScope(s))...)
}

func parseNPM(path string) (Manifest, error) {
	data, err := readFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var pj packageJSON
	if err := json.Unmarshal(data, &pj); err != nil {
		return Manifest{}, err
	}
	m := Manifest{Name: pj.Name, Version: pj.Version}
	m.Deps = addDeps(m.Deps, pj.Dependencies, ScopeRuntime)
	m.Deps = addDeps(m.Deps, pj.DevDependencies, ScopeDev)
	m.Deps = addDeps(m.Deps, pj.PeerDependencies, ScopePeer)
	m.Deps = addDeps(m.Deps, pj.OptionalDependencies, ScopeOptional)

	if lockPath, ok := siblingFile(path, "package-lock.json"); ok {
		if err := readNPMLock(lockPath, &m); err != nil {
			return Manifest{}, err
		}
	}
	return m, nil
}

const nodeModules = "node_modules/"

// lockKeys returns the install locations of a lock file, top level
// installs first, so they win when a name repeats.
func lockKeys(lf npmLockFile) []string {
	var keys []string
	for k := range lf.Packages {
		if strings.Contains(k, nodeModules) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		di := strings.Count(keys[i], nodeModules)
		dj := strings.Count(keys[j], nodeModules)
		if di != dj {
			return di < dj
		}
		return keys[i] < keys[j]
	})
	return keys
}

// readNPMLock reads lockfileVersion 2 and 3, which list every
// installed package under "packages". Older lock files are ignored.
func readNPMLock(lockPath string, m *Manifest) error {
	data, err := readFile(lockPath)
	if err != nil {
		return err
	}
	var lf npmLockFile
	if err := json.Unmarshal(data, &lf); err != nil {
		return err
	}
	m.LockPath = lockPath
	m.Locked = map[string]string{}
	for _, k := range lockKeys(lf) {
		p := lf.Packages[k]
		name := k[strings.LastIndex(k, nodeModules)+len(nodeModules):]
		if strings.Count(k, nodeModules) == 1 {
			m.Locked[name] = p.Version
		}
		m.Lock = append(m.Lock, lockedNPM(lf, k, name, p))
	}
	return nil
}

func lockedNPM(
	lf npmLockFile, key, name string, p npmLockPkg,
) LockedPkg {
	scope := ScopeRuntime
	if p.Dev {
		scope = ScopeDev
	}
	lp := LockedPkg{Name: name, Version: p.Version}
	lp.Deps = addDeps(lp.Deps, p.Dependencies, scope)
	lp.Deps = addDeps(lp.Deps, p.PeerDependencies, ScopePeer)
	lp.Deps = addDeps(lp.Deps, p.OptionalDependencies, ScopeOptional)
	for i := range lp.Deps {
		lp.Deps[i].Resolved = resolveNPM(lf, key, lp.Deps[i].Name)
	}
	return lp
}

// resolveNPM finds the version npm would load for name when it is
// required by the package installed at key. Node looks in the
// package's own node_modules first, then in each parent's, up to the
// top level.
func resolveNPM(lf npmLockFile, key, name string) string {
	base := key
	for {
		cand := nodeModules + name
		if base != "" {
			cand = base + "/" + cand
		}
		if p, ok := lf.Packages[cand]; ok {
			return p.Version
		}
		if base == "" {
			return ""
		}
		i := strings.LastIndex(base, nodeModules)
		if i < 0 {
			base = ""
		} else {
			base = strings.TrimSuffix(base[:i], "/")
		}
	}
}
