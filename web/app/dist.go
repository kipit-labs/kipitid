//go:build !js

package app

import "embed"

//go:embed all:dist
var distFS embed.FS
