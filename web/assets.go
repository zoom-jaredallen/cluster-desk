package web

import "embed"

// Assets contains the production client built by Vite before Go compilation.
//
//go:embed all:dist
var Assets embed.FS
