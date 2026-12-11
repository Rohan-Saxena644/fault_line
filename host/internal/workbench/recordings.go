package workbench

import (
	"os"
	"path/filepath"
	"strings"
)

// A capture lives directly under the output root or inside one acceptance suite.
func recordingDirectories(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var direct, suites []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		location := filepath.Join(root, entry.Name())
		if validRunID(entry.Name()) {
			direct = append(direct, location)
		} else if strings.HasPrefix(entry.Name(), "acceptance-") {
			children, _ := os.ReadDir(location)
			for _, child := range children {
				if child.IsDir() && validRunID(child.Name()) {
					suites = append(suites, filepath.Join(location, child.Name()))
				}
			}
		}
	}
	return append(direct, suites...), nil
}

func runDirectory(root, id string) string {
	direct := filepath.Join(root, id)
	if info, err := os.Stat(direct); err == nil && info.IsDir() {
		return direct
	}
	directories, _ := recordingDirectories(root)
	for _, directory := range directories {
		if filepath.Base(directory) == id {
			return directory
		}
	}
	return direct
}
