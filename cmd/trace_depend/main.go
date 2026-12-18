// command trace_depend provides main CLI.
package main

import (
	"flag"
	"fmt"
	"os"

	"go.bfi.io/yourorg/trace_depend"
)

func main() {
	showVersion := flag.Bool("v", false, "Show version and exit.")
	flag.Parse()

	dummy := trace_depend.NewDummy("hello world")
	if *showVersion {
		fmt.Printf("trace_depend version: %s, revision: %s\n",
			trace_depend.Version, trace_depend.Revision)
		os.Exit(0)
	}

	fmt.Println(dummy.Path)
}
