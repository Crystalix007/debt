// Command debt is the deterministic, evidence-backed software-debt analyzer.
package main

import (
	"os"

	"github.com/Crystalix007/debt/internal/cli"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:], os.Stdout, os.Stderr))
}
