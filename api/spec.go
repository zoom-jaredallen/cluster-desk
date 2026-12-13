// Package api embeds the versioned HTTP contract served with the binary.
package api

import _ "embed"

//go:embed openapi.json
var OpenAPI []byte

// ViewerSchema is the editor schema supplied with offline v2 starters.
//
//go:embed module-v2.schema.json
var ViewerSchema []byte
