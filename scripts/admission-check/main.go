// Check the disk and VM manifests with Kubernetes admission using dryRun=All.
// The transport refuses every operation except GET and dry-run POST.
package main

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"
)

type dry struct{ rt http.RoundTripper }

func (d dry) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	switch r.Method {
	case "POST":
		u := *r.URL
		q := u.Query()
		q.Set("dryRun", "All")
		u.RawQuery = q.Encode()
		r.URL = &u
	case "GET":
	default:
		return nil, fmt.Errorf("dry-run check refuses %s", r.Method)
	}
	return d.rt.RoundTrip(r)
}
func main() {
	ns := flag.String("namespace", "", "namespace containing a ready DataVolume")
	disk := flag.String("disk", "", "existing ready DataVolume to use in dry-run VM templates")
	flag.Parse()
	if !kube.Label(*ns) || !kube.Name(*disk) {
		fmt.Fprintln(os.Stderr, "Supply -namespace and -disk")
		os.Exit(2)
	}
	if err := run(*ns, *disk); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ns, disk string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	conn, err := kube.Local(ctx, "")
	if err != nil {
		return err
	}
	defer conn.Close()
	c := conn.Client("")
	c.Transport = dry{c.Transport}
	name := fmt.Sprintf("clusterdesk-preview-%d", time.Now().Unix())
	if _, err := storage.Start(ctx, c, conn.Base, ns, storage.Create{Name: name, Format: "QCOW2", CapacityGiB: 4}); err != nil {
		return err
	}
	fmt.Println("Upload DataVolume admitted (server dry-run)")
	for _, arch := range []string{"arm64", "amd64"} {
		if err := storage.CreateVM(ctx, c, conn.Base, ns, storage.VMCreate{Name: name + "-" + arch, Disk: disk, Architecture: arch, CPU: 1, MemoryGiB: 1}); err != nil {
			return err
		}
		fmt.Println(arch, "VM admitted (server dry-run)")
	}
	return nil
}
