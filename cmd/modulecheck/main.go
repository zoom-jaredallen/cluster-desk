// modulecheck validates a directory of packaged resource viewers using the server's loader.
package main

import (
	"clusterdesk.local/clusterdesk/internal/modules"
	"flag"
	"fmt"
	"os"
)

func main() {
	dir := flag.String("dir", "", "module package directory")
	key := flag.String("public-key", "", "trusted Ed25519 public key in PEM format")
	flag.Parse()
	if *dir == "" || *key == "" {
		flag.Usage()
		os.Exit(2)
	}
	r, err := modules.NewVerified(*dir, *key)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Available modules:", r.Names())
}
