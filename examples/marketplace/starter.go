// Package marketplace supplies an offline application starter without chart binaries.
package marketplace

import "embed"

//go:embed jellyfin/template.yaml jellyfin/chart.lock.json jellyfin/scenario.json jellyfin/README.md
var Starter embed.FS
