// command trace_depend reads dependency manifests of many languages
// from one or more folders and shows who depends on whom.
package main

import "os"

func main() {
	os.Exit(Run(os.Args[1:], os.Stdout, os.Stderr))
}
