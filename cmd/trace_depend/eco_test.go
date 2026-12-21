package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, dir, rel, content string) string {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

// parseWith runs the parser registered for a file name.
func parseWith(t *testing.T, name, content string) Manifest {
	t.Helper()
	p := writeFile(t, t.TempDir(), name, content)
	for _, ps := range Parsers {
		if ps.Match(name) {
			m, err := ps.Parse(p)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return m
		}
	}
	t.Fatalf("no parser matches %s", name)
	return Manifest{}
}

func depMap(m Manifest) map[string]Dep {
	out := map[string]Dep{}
	for _, d := range m.Deps {
		out[d.Name] = d
	}
	return out
}

type want struct {
	constraint string
	scope      Scope
}

func checkDeps(t *testing.T, m Manifest, wants map[string]want) {
	t.Helper()
	got := depMap(m)
	if len(got) != len(wants) {
		t.Errorf("got %d deps, want %d: %+v",
			len(got), len(wants), m.Deps)
	}
	for name, w := range wants {
		d, ok := got[name]
		if !ok {
			t.Errorf("missing dep %q", name)
			continue
		}
		if d.Constraint != w.constraint || d.Scope != w.scope {
			t.Errorf("%s: got %q %s, want %q %s",
				name, d.Constraint, d.Scope, w.constraint, w.scope)
		}
	}
}

func TestParseGoMod(t *testing.T) {
	m := parseWith(t, "go.mod", `module example.com/app

go 1.20

require github.com/a/direct v1.2.3

require (
	github.com/b/grouped v0.4.0
	github.com/c/pinned v1.0.0 // indirect
)

replace github.com/a/direct => ../direct
`)
	if m.Name != "example.com/app" {
		t.Errorf("name = %q", m.Name)
	}
	checkDeps(t, m, map[string]want{
		"github.com/a/direct":  {"v1.2.3", ScopeRuntime},
		"github.com/b/grouped": {"v0.4.0", ScopeRuntime},
		"github.com/c/pinned":  {"v1.0.0", ScopeIndirect},
	})
}

func TestParseNPM(t *testing.T) {
	m := parseWith(t, "package.json", `{
	"name": "web", "version": "1.0.0",
	"dependencies": {"next": "16.5.1"},
	"devDependencies": {"vitest": "^5"},
	"peerDependencies": {"react": ">=19"},
	"optionalDependencies": {"fsevents": "*"}
}`)
	if m.Name != "web" || m.Version != "1.0.0" {
		t.Errorf("name/version = %q %q", m.Name, m.Version)
	}
	checkDeps(t, m, map[string]want{
		"next":     {"16.5.1", ScopeRuntime},
		"vitest":   {"^5", ScopeDev},
		"react":    {">=19", ScopePeer},
		"fsevents": {"*", ScopeOptional},
	})
}

func TestParseComposer(t *testing.T) {
	m := parseWith(t, "composer.json", `{
	"name": "Vendor/App",
	"require": {"php": ">=8.2", "ext-curl": "*", "vendor/lib": "^2.3"},
	"require-dev": {"phpunit/phpunit": "^11"}
}`)
	checkDeps(t, m, map[string]want{
		"php":             {">=8.2", ScopePlatform},
		"ext-curl":        {"*", ScopePlatform},
		"vendor/lib":      {"^2.3", ScopeRuntime},
		"phpunit/phpunit": {"^11", ScopeDev},
	})
}

func TestParseRequirements(t *testing.T) {
	m := parseWith(t, "requirements.txt", `# comment
-r other.txt
requests[socks]>=2.0 ; python_version > "3"
Flask_Login==0.6
numpy
`)
	checkDeps(t, m, map[string]want{
		"requests":    {">=2.0", ScopeRuntime},
		"Flask_Login": {"==0.6", ScopeRuntime},
		"numpy":       {"", ScopeRuntime},
	})
}

func TestParseRequirementsDevFile(t *testing.T) {
	m := parseWith(t, "requirements-dev.txt", "pytest>=8\n")
	checkDeps(t, m, map[string]want{"pytest": {">=8", ScopeDev}})
}

func TestParsePyproject(t *testing.T) {
	m := parseWith(t, "pyproject.toml", `
[project]
name = "svc"
version = "0.1.0"
dependencies = ["httpx>=0.27", "pydantic (>=2)"]

[project.optional-dependencies]
cli = ["click>=8"]

[tool.poetry.dependencies]
python = "^3.11"
rich = {version = "^13", extras = ["x"]}

[tool.poetry.group.test.dependencies]
pytest = "^8"
`)
	if m.Name != "svc" {
		t.Errorf("name = %q", m.Name)
	}
	checkDeps(t, m, map[string]want{
		"httpx":    {">=0.27", ScopeRuntime},
		"pydantic": {">=2", ScopeRuntime},
		"click":    {">=8", ScopeOptional},
		"python":   {"^3.11", ScopePlatform},
		"rich":     {"^13", ScopeRuntime},
		"pytest":   {"^8", ScopeDev},
	})
}

func TestParseCargo(t *testing.T) {
	m := parseWith(t, "Cargo.toml", `
[package]
name = "tool"
version = "0.2.0"

[dependencies]
serde = "1.0"
local = { path = "../local" }
tokio = { version = "1", features = ["full"] }

[dev-dependencies]
proptest = "1"
`)
	checkDeps(t, m, map[string]want{
		"serde":    {"1.0", ScopeRuntime},
		"local":    {"path ../local", ScopeRuntime},
		"tokio":    {"1", ScopeRuntime},
		"proptest": {"1", ScopeDev},
	})
}

func TestParseGemfile(t *testing.T) {
	m := parseWith(t, "Gemfile", `source "https://rubygems.org"
gem "rails", "~> 7.1"
if ENV["X"]
  gem "extra"
end
group :development, :test do
  gem "rspec", ">= 3.0", "< 4"
end
gem "pg"
`)
	checkDeps(t, m, map[string]want{
		"rails": {"~> 7.1", ScopeRuntime},
		"extra": {"", ScopeRuntime},
		"rspec": {">= 3.0, < 4", ScopeDev},
		"pg":    {"", ScopeRuntime},
	})
}

func TestParsePOM(t *testing.T) {
	m := parseWith(t, "pom.xml", `<project>
  <parent><groupId>org.acme</groupId><version>3.0</version></parent>
  <artifactId>svc</artifactId>
  <dependencyManagement><dependencies>
    <dependency>
      <groupId>x</groupId>
      <artifactId>managed</artifactId>
      <version>1</version>
    </dependency>
  </dependencies></dependencyManagement>
  <dependencies>
    <dependency>
      <groupId>org.slf4j</groupId>
      <artifactId>slf4j-api</artifactId>
      <version>2.0.9</version>
    </dependency>
    <dependency>
      <groupId>junit</groupId>
      <artifactId>junit</artifactId>
      <version>4.13</version>
      <scope>test</scope>
    </dependency>
  </dependencies>
</project>`)
	if m.Name != "org.acme:svc" || m.Version != "3.0" {
		t.Errorf("name/version = %q %q", m.Name, m.Version)
	}
	checkDeps(t, m, map[string]want{
		"org.slf4j:slf4j-api": {"2.0.9", ScopeRuntime},
		"junit:junit":         {"4.13", ScopeDev},
	})
}

func TestParseCsproj(t *testing.T) {
	m := parseWith(t, "App.csproj", `<Project Sdk="Microsoft.NET.Sdk">
  <ItemGroup>
    <PackageReference Include="Newtonsoft.Json" Version="13.0.3" />
    <ProjectReference Include="..\Core\Core.csproj" />
  </ItemGroup>
</Project>`)
	if m.Name != "App" {
		t.Errorf("name = %q", m.Name)
	}
	checkDeps(t, m, map[string]want{
		"Newtonsoft.Json": {"13.0.3", ScopeRuntime},
		"Core":            {"project", ScopeRuntime},
	})
}

func TestParseBadFileReturnsError(t *testing.T) {
	p := writeFile(t, t.TempDir(), "package.json", "{not json")
	if _, err := parseNPM(p); err == nil {
		t.Error("want an error for invalid JSON")
	}
}
