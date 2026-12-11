//go:build !workbench_ui

package workbench

import "io/fs"

func workbenchAssets() fs.FS { return nil }
