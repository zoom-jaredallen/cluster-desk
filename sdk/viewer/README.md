# Go SDK for Cluster Desk viewers

Use this package from a build tool when you need to generate, inspect or sign
a v2 viewer. It calls the same strict validator and projection code as the
server. For a first project, the prebuilt `deskapp` CLI skips Go setup.

## Try the example

From the module root (the developer kit's `go-sdk` directory or a source
checkout), run `go test ./sdk/viewer -run ExampleInspect -v`. Building from
source requires the Go version in `go.mod` and access to the pinned modules
or a populated local cache.

For a separate Go project, point `DESK` at the absolute path of that module
root. With a clean consumer module and a matching checkout, run these commands
before importing the SDK. The second replacement matches the KubeVirt client
pin. Go does not inherit replacements from dependencies.

```sh
go mod edit -require=clusterdesk.local/clusterdesk@v0.0.0 \
  -replace=clusterdesk.local/clusterdesk="$DESK"
go mod edit -replace=k8s.io/kube-openapi=k8s.io/kube-openapi@v0.0.0-20260317180543-43fb72c5454a
```

Save the following as `main.go` in the consumer project and run
`go run -mod=mod .`. The report lists one namespaced resource and no live
access decision. No Kubernetes context is required.

```go
package main

import (
    "encoding/json"
    "log"
    "os"

    "clusterdesk.local/clusterdesk/sdk/viewer"
)

func main() {
    data, err := viewer.Encode(viewer.Manifest{
        APIVersion: viewer.APIVersion, Name: "lab-widgets", Version: "1.0.0",
        Resources: []viewer.Resource{{
            Group: "example.org", Version: "v1", Resource: "widgets", Kind: "Widget",
            Columns: map[string]string{"Phase": "status.phase"},
        }},
    })
    if err != nil { log.Fatal(err) }
    report, err := viewer.Inspect(data)
    if err != nil { log.Fatal(err) }
    if err := json.NewEncoder(os.Stdout).Encode(report); err != nil { log.Fatal(err) }
}
```

## Validate, preview and sign

- Use `Check` on the original bytes to catch unknown fields, repeated JSON
  keys, invalid resource definitions and reserved names. `Inspect` adds a
  digest and the required API and verb for each resource.
- `Preview` takes the same manifest bytes and a JSON array of synthetic
  objects. Declare only fields suitable for display. Test Ready, unhealthy,
  and empty examples. Keep real cluster data out of sample files.
- `Sign` takes validated bytes and an Ed25519 private key and returns a
  detached base64 signature. `ParsePrivateKey` expects a single unencrypted
  PKCS#8 PEM. Protect the key outside the package and server. Never pass
  it to a viewer or browser. Write only the manifest and detached signature
  to the distribution.
- `Verify` takes the original bytes, signature and separately trusted public
  key. `ParsePublicKey` expects a PKIX PEM. Compare `Fingerprint` with an
  independently approved fingerprint. A valid signature establishes who
  signed the bytes. Cluster Desk handles authentication and checks scope,
  API availability and Kubernetes access at runtime.

The SDK has no API for executable plugins, arbitrary field paths, kubeconfig
access, Helm installation or privilege changes. A viewer can describe a
read-only table. A privileged action requires an approved platform adapter.
