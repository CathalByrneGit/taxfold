// Command taxfold organises a person's tax records and compiles what they need to file.
package main

import (
	"fmt"
	"os"
)

const version = "0.0.0-dev"

const notice = "Prepared by taxfold. Not tax advice. Check figures before filing."

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println("taxfold", version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "taxfold: unknown command %q (not built yet, see docs/PLAN.md)\n", os.Args[1])
		os.Exit(2)
	}
}

func usage() {
	fmt.Println(`taxfold - organise your tax records (Ireland first)

Commands:
  version   print version
  help      show this help

Planned: import, review, compute, report, explain (see docs/PLAN.md)

` + notice)
}
