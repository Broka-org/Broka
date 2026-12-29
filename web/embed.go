package web

import "embed"

//go:embed templates/* blog/* static
var FS embed.FS
