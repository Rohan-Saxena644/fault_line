package workbench

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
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

type campaignFile struct {
	Name    string    `json:"name"`
	Updated time.Time `json:"updated"`
}

var suiteName = regexp.MustCompile("^acceptance-[0-9]+$")

func (a *API) campaignPath(name string) (string, os.FileInfo) {
	if !suiteName.MatchString(name) {
		return "", nil
	}
	dir := filepath.Join(a.options.Directory, name)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return "", nil
	}
	path := filepath.Join(dir, "acceptance.html")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil
	}
	return path, info
}

func (a *API) campaigns(w http.ResponseWriter, _ *http.Request) {
	entries, err := os.ReadDir(a.options.Directory)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		problem(w, http.StatusInternalServerError, "could not read campaign directory")
		return
	}
	reports := []campaignFile{}
	for _, entry := range entries {
		if _, info := a.campaignPath(entry.Name()); info != nil {
			reports = append(reports, campaignFile{entry.Name(), info.ModTime().UTC()})
		}
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Updated.After(reports[j].Updated) })
	jsonResponse(w, http.StatusOK, reports)
}

func (a *API) campaignReport(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("suite")
	path, info := a.campaignPath(name)
	if info == nil {
		problem(w, http.StatusNotFound, "campaign report unavailable")
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=faultline-"+name+".html")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	http.ServeFile(w, r, path)
}
