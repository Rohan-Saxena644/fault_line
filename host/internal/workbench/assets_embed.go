//go:build workbench_ui

package workbench

import (
	"embed"
	"io/fs"
)

//go:embed dist
var builtWorkbench embed.FS

func workbenchAssets() fs.FS {
	files, err := fs.Sub(builtWorkbench, "dist")
	if err != nil {
		panic(err)
	}
	return files
}
