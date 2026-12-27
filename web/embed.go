package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var bundle embed.FS

func Files() fs.FS { f, _ := fs.Sub(bundle, "dist"); return f }
