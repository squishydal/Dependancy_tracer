package main

import (
	"encoding/xml"
	"strings"
)

var mavenParser = Parser{
	Ecosystem: "maven",
	Norm:      identity,
	Match:     func(base string) bool { return base == "pom.xml" },
	Parse:     parsePOM,
}

var nugetParser = Parser{
	Ecosystem: "nuget",
	Norm:      lower,
	Match: func(base string) bool {
		return strings.HasSuffix(base, ".csproj")
	},
	Parse: parseCsproj,
}

type pomDependency struct {
	GroupID    string `xml:"groupId"`
	ArtifactID string `xml:"artifactId"`
	Version    string `xml:"version"`
	Scope      string `xml:"scope"`
}

type pomFile struct {
	GroupID    string `xml:"groupId"`
	ArtifactID string `xml:"artifactId"`
	Version    string `xml:"version"`
	Parent     struct {
		GroupID string `xml:"groupId"`
		Version string `xml:"version"`
	} `xml:"parent"`
	Dependencies struct {
		Dependency []pomDependency `xml:"dependency"`
	} `xml:"dependencies"`
}

// parsePOM reads the direct dependencies of a pom. It does not
// resolve properties such as ${spring.version}, parent poms, or
// dependencyManagement, so a version may print as the raw property.
func parsePOM(path string) (Manifest, error) {
	data, err := readFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var p pomFile
	if err := xml.Unmarshal(data, &p); err != nil {
		return Manifest{}, err
	}
	group, version := p.GroupID, p.Version
	if group == "" {
		group = p.Parent.GroupID
	}
	if version == "" {
		version = p.Parent.Version
	}
	m := Manifest{Name: group + ":" + p.ArtifactID, Version: version}
	for _, d := range p.Dependencies.Dependency {
		scope := ScopeRuntime
		if d.Scope == "test" {
			scope = ScopeDev
		}
		name := d.GroupID + ":" + d.ArtifactID
		m.Deps = append(m.Deps, dep(name, d.Version, scope))
	}
	return m, nil
}

type csprojGroup struct {
	PackageReference []struct {
		Include string `xml:"Include,attr"`
		Version string `xml:"Version,attr"`
	} `xml:"PackageReference"`
	ProjectReference []struct {
		Include string `xml:"Include,attr"`
	} `xml:"ProjectReference"`
}

type csprojFile struct {
	ItemGroup []csprojGroup `xml:"ItemGroup"`
}

// fileStem returns the name of a file without folders or extension.
// It accepts Windows and Unix separators.
func fileStem(p, ext string) string {
	p = p[strings.LastIndexAny(p, `/\`)+1:]
	return strings.TrimSuffix(p, ext)
}

// parseCsproj reads PackageReference and ProjectReference items. A
// ProjectReference points at another project, which makes it a link
// between folders. A Version written as a child element is not read.
func parseCsproj(path string) (Manifest, error) {
	data, err := readFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var f csprojFile
	if err := xml.Unmarshal(data, &f); err != nil {
		return Manifest{}, err
	}
	m := Manifest{Name: fileStem(path, ".csproj")}
	for _, g := range f.ItemGroup {
		for _, r := range g.PackageReference {
			m.Deps = append(m.Deps,
				dep(r.Include, r.Version, ScopeRuntime))
		}
		for _, r := range g.ProjectReference {
			name := fileStem(r.Include, ".csproj")
			m.Deps = append(m.Deps, dep(name, "project", ScopeRuntime))
		}
	}
	return m, nil
}
