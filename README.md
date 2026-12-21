
# trace_depend

Shows which package depends on which, across one or more folders and
across languages. It reads manifests and lock files and does not run
any package manager.

## Build

	make install    # puts trcd in ~/.local/bin, set BINDIR to change
	trcd help

`make build` leaves a `trace_depend` binary in this folder instead.

## Usage

	trcd list [dir...]
	trcd tree [NAME [dir...]]
	trcd why  FROM TO [dir...]
	trcd dot  [dir...]
	trcd html [dir...] > graph.html

| Flag | Commands | Meaning |
|---|---|---|
| `-p` | all | production only, hide dev dependencies |
| `-e ECO` | all | limit name lookup to one ecosystem |
| `-skip a,b` | all | extra folder names to skip |
| `-r` | tree | who needs NAME |
| `-d N` | tree, why | stop after N levels |
| `-max N` | why | print at most N paths, 10 if unset |
| `-l` | html | add links from lock files |

Flags can go anywhere after the command. `tree` without a NAME shows
the project in the current folder. With arguments, the first one is
the NAME and the rest are folders.

Without a `dir`, the current folder is scanned. Give several to scan
several projects into one graph.

A package that one folder requires and another folder declares is the
same node. That is how a dependency crosses folders.

Examples:

	# every project found, with how many local projects use it
	trcd list ~/code/zapcore ~/code/zapstore

	# what zapstore needs, without dev dependencies
	trcd tree zapstore -p ~/code

	# who needs zapcore
	trcd tree zapcore -r ~/code

	# why does this project end up with minimatch
	trcd why stubnx minimatch ~/code/stubnx

	# whole graph for Graphviz
	trcd dot ~/code | dot -Tsvg > deps.svg

	# one HTML page, no tools needed to open it
	trcd html ~/code/zapcore ~/code/zapstore > graph.html

`html` writes one self-contained file, drawn like the graph view in
Obsidian. Each package is a dot and each requirement is an arrow that
points from the package to what it requires. Linked dots sit close
together. A project with no links to anything shown sits apart from
the rest. Dot size follows the number of links. Drag a dot to move it, drag the background to pan, scroll to
zoom, and use Fit to see everything. Hover or focus a dot to light up
its links and read the constraints. Click to pin it. A table view lists
the same links.

Three checkboxes filter the graph: external packages, dev, and
platform (`php`, `ext-*`). With two or more local projects, external
packages start hidden so the links between projects stay readable.
Only links from manifests are drawn. Add `-l` to include links from
lock files, which can mean hundreds of dots. 513 dots settle in about
1.7 seconds (median of 5 runs) on one machine. 2,000 dots took 7 to 18
seconds in an earlier version and have not been measured again.

`testdata/shop` has five Go modules to try it on. Four need each
other and `lonely` does not.

	trcd html testdata/shop > shop.html

`zapcore` matches `bfitech/zapcore`. When a name exists in several
ecosystems, add `-e npm` or write `npm:core`.

In a tree, `[locked X]` is the version the lock file resolved. `(*)`
marks a package whose subtree is printed elsewhere, and `(cycle)`
marks a package that requires something above it. `<- file` marks an
edge that comes from a lock file, which describes the released
version and can differ from the local source of the same package.

## Supported manifests

| Ecosystem | Manifest | Lock file read |
|---|---|---|
| go | `go.mod` | none, go.mod holds resolved versions |
| npm | `package.json` | `package-lock.json`, lockfileVersion 2 and 3 |
| composer | `composer.json` | `composer.lock` |
| pypi | `requirements*.txt`, `pyproject.toml` | none |
| cargo | `Cargo.toml` | `Cargo.lock` |
| gem | `Gemfile` | none |
| maven | `pom.xml` | none |
| nuget | `*.csproj` | none |

The scanner skips `node_modules`, `vendor`, `dist`, `build`, `target`,
`venv`, `__pycache__`, and every folder whose name starts with a dot.
Add more with `-skip a,b`.

## Limits

- A package is one node per ecosystem and name. If a lock file holds
  two versions of a package, the node lists both, and each edge shows
  the version it resolved to.
- `pom.xml` properties such as `${spring.version}` are not resolved,
  and neither are parent poms or `dependencyManagement`.
- A `.csproj` version written as a child element is not read.
- A `Gemfile` names no project, so the folder name is used.
- Only npm, composer, and cargo lock files give transitive edges. The
  other ecosystems show direct requirements only.
- `requirements.txt` and `pyproject.toml` in one folder are two
  manifests of one project, and a project whose name differs from its
  folder gets two nodes.

## Add a language

All code lives in `cmd/trace_depend/`. Add a `Parser` to `Parsers` in
`model.go` and write its parse function in a new `eco_<name>.go`. A
parser reads one file and returns a `Manifest`. It does not touch the
graph. Add a case to `eco_test.go`. The root package holds only
`version.go`, which the Makefile fills in at build time.

## Development

	make lint
	go test ./...

Based on `workflow/stubgo@master`.
