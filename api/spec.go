// Package api embeds the versioned HTTP contract served with the binary.
package api

import _ "embed"

//go:embed openapi.json
var OpenAPI []byte
