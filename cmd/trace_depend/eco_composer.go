package main

import (
	"encoding/json"
	"strings"
)

var composerParser = Parser{
	Ecosystem: "composer",
	Norm:      lower,
	Match: func(base string) bool {
		return base == "composer.json"
	},
	Parse: parseComposer,
}

type composerJSON struct {
	Name       string
	Version    string
	Require    map[string]string
	RequireDev map[string]string `json:"require-dev"`
}

type composerLockPkg struct {
	Name    string
	Version string
	Require map[string]string
}

type composerLockFile struct {
	Packages    []composerLockPkg
	PackagesDev []composerLockPkg `json:"packages-dev"`
}

// platformPrefixes name requirements on the runtime, not on packages.
var platformPrefixes = []string{"php-", "ext-", "lib-", "composer-"}

// composerScope separates the runtime itself from real packages.
func composerScope(def Scope) func(string) Scope {
	return func(name string) Scope {
		if name == "php" {
			return ScopePlatform
		}
		for _, p := range platformPrefixes {
			if strings.HasPrefix(name, p) {
				return ScopePlatform
			}
		}
		return def
	}
}

func parseComposer(path string) (Manifest, error) {
	data, err := readFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var cj composerJSON
	if err := json.Unmarshal(data, &cj); err != nil {
		return Manifest{}, err
	}
	m := Manifest{Name: cj.Name, Version: cj.Version}
	req := sortedDeps(cj.Require, composerScope(ScopeRuntime))
	dev := sortedDeps(cj.RequireDev, composerScope(ScopeDev))
	m.Deps = append(append(m.Deps, req...), dev...)

	if lockPath, ok := siblingFile(path, "composer.lock"); ok {
		if err := readComposerLock(lockPath, &m); err != nil {
			return Manifest{}, err
		}
	}
	return m, nil
}

func readComposerLock(lockPath string, m *Manifest) error {
	data, err := readFile(lockPath)
	if err != nil {
		return err
	}
	var lf composerLockFile
	if err := json.Unmarshal(data, &lf); err != nil {
		return err
	}
	m.LockPath = lockPath
	m.Locked = map[string]string{}
	lockGroup(m, lf.Packages, ScopeRuntime)
	lockGroup(m, lf.PackagesDev, ScopeDev)
	return nil
}

func lockGroup(m *Manifest, pkgs []composerLockPkg, scope Scope) {
	for _, p := range pkgs {
		m.Locked[p.Name] = p.Version
		m.Lock = append(m.Lock, LockedPkg{
			Name:    p.Name,
			Version: p.Version,
			Deps:    sortedDeps(p.Require, composerScope(scope)),
		})
	}
}
