// modulecheck validates a directory of packaged resource viewers using the server's loader.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"clusterdesk.local/clusterdesk/internal/modules"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, diagnostic io.Writer) int {
	flags := flag.NewFlagSet("modulecheck", flag.ContinueOnError)
	flags.SetOutput(diagnostic)
	dir := flags.String("dir", "", "module package directory (omit to validate only the trust key)")
	key := flags.String("public-key", "", "trusted Ed25519 public key in PEM format")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *key == "" || flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	r, err := modules.NewVerified(*dir, *key)
	if err != nil {
		fmt.Fprintln(diagnostic, err)
		return 1
	}
	fmt.Fprintln(out, "Available modules:", r.Names())
	return 0
}
