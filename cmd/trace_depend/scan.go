package main

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// skipDirs holds folders that contain other people's manifests or
// build output. Scanning them would add thousands of unrelated
// packages next to the real projects.
var skipDirs = map[string]bool{
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"venv":         true,
	"__pycache__":  true,
}

// scanner collects one graph and the errors met on the way.
type scanner struct {
	g    *Graph
	skip map[string]bool
	done map[string]bool
	errs []error
}

// skipDir reports whether a folder is not worth entering. The root
// itself is always entered.
func (s *scanner) skipDir(root, path, name string) bool {
	if path == root {
		return false
	}
	return skipDirs[name] || s.skip[name] ||
		strings.HasPrefix(name, ".")
}

func (s *scanner) visit(root string) fs.WalkDirFunc {
	return func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			s.errs = append(s.errs, err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
		case d.IsDir() && s.skipDir(root, path, d.Name()):
			return fs.SkipDir
		case !d.IsDir():
			s.file(path, d.Name())
		}
		return nil
	}
}

// file parses path with the first parser that claims its name.
func (s *scanner) file(path, name string) {
	if s.done[path] {
		return
	}
	for _, p := range Parsers {
		if p.Match(name) {
			s.done[path] = true
			s.parse(p, path)
			return
		}
	}
}

func (s *scanner) parse(p Parser, path string) {
	m, err := p.Parse(path)
	if err != nil {
		s.errs = append(s.errs, fmt.Errorf("%s: %w", path, err))
		return
	}
	m.Ecosystem, m.Path = p.Ecosystem, path
	if m.Name == "" {
		m.Name = filepath.Base(filepath.Dir(path))
	}
	s.g.Add(m)
}

// Scan walks every root, parses each manifest it knows, and returns
// one graph. A manifest that fails to parse is reported in the error
// list and does not stop the scan. Hidden folders are skipped.
func Scan(roots, extraSkip []string) (*Graph, []error) {
	s := &scanner{
		g:    NewGraph(),
		skip: map[string]bool{},
		done: map[string]bool{},
	}
	for _, name := range extraSkip {
		s.skip[name] = true
	}
	for _, root := range roots {
		abs, err := filepath.Abs(root)
		if err == nil {
			err = filepath.WalkDir(abs, s.visit(abs))
		}
		if err != nil {
			s.errs = append(s.errs, err)
		}
	}
	return s.g, s.errs
}
