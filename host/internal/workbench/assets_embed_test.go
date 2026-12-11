//go:build workbench_ui

package workbench

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"faultline/internal/runner"
)

func TestWorkbenchAssetsAndAPI(t *testing.T) {
	handler := New(context.Background(), runner.Connection{}, runner.Options{Directory: t.TempDir()}).Handler()
	index := request(handler, http.MethodGet, "/", "")
	if index.Code != http.StatusOK || !strings.Contains(index.Body.String(), "FaultLine Workbench") {
		t.Fatalf("workbench index: %d %s", index.Code, index.Body)
	}
	paths := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+)"`).FindAllStringSubmatch(index.Body.String(), -1)
	if len(paths) < 2 {
		t.Fatal("missing compiled workbench assets")
	}
	for _, path := range paths {
		res := request(handler, http.MethodGet, path[1], "")
		if res.Code != http.StatusOK || res.Body.Len() == 0 {
			t.Fatalf("asset %s: %d", path[1], res.Code)
		}
	}
	if res := request(handler, http.MethodGet, "/api/target", ""); res.Code != http.StatusOK ||
		!strings.Contains(res.Body.String(), `"connected":false`) {
		t.Fatalf("target API: %d %s", res.Code, res.Body)
	}
	if res := request(handler, http.MethodGet, "/api/nonexistent", ""); res.Code != http.StatusNotFound {
		t.Fatalf("unknown API route: %d", res.Code)
	}
}
