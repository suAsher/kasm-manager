package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

func staticHandler(assets fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(assets))
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/api/") {
			http.NotFound(writer, request)
			return
		}
		cleanPath := strings.TrimPrefix(path.Clean(request.URL.Path), "/")
		if cleanPath == "." || cleanPath == "" {
			cleanPath = "index.html"
		}
		if _, err := fs.Stat(assets, cleanPath); err != nil {
			request.URL.Path = "/index.html"
		}
		fileServer.ServeHTTP(writer, request)
	})
}
