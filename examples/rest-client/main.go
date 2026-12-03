// The example reads Cluster Desk through its public Go client.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"os"

	"clusterdesk.local/clusterdesk/api/client"
)

func main() {
	namespace := flag.String("namespace", "default", "Kubernetes namespace to read")
	module := flag.String("module", "", "Optional module name, such as certificates or gitops")
	flag.Parse()
	base := os.Getenv("CLUSTERDESK_URL")
	if base == "" {
		base = "http://127.0.0.1:8077"
	}
	api, err := client.New(base, os.Getenv("CLUSTERDESK_TOKEN"), nil)
	if err != nil {
		log.Fatal(err)
	}
	var response any
	if *module == "" {
		response, err = api.Inventory(context.Background(), *namespace)
	} else {
		response, err = api.Module(context.Background(), *namespace, *module)
	}
	if err != nil {
		log.Fatal(err)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(response); err != nil {
		log.Fatal(err)
	}
}
