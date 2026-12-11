package workbench

import (
	"io/fs"
	"net/http"
)

func serveWorkbench(mux *http.ServeMux, files fs.FS) {
	if files == nil {
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Workbench assets are unavailable. Build with make workbench.", http.StatusServiceUnavailable)
		})
		return
	}
	server := http.FileServer(http.FS(files))
	mux.Handle("GET /{$}", server)
	mux.Handle("GET /assets/", server)
}
