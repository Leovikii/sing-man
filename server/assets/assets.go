package assets

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

func Frontend() fs.FS {
	files, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return files
}
