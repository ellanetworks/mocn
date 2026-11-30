package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

func Frontend(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !exists(fsys, "index.html") {
			http.NotFound(w, r)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/assets/") {
			if isDir(fsys, r.URL.Path) {
				http.NotFound(w, r)
				return
			}

			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			files.ServeHTTP(w, r)

			return
		}

		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}

		if !exists(fsys, r.URL.Path) || (r.URL.Path != "/" && isDir(fsys, r.URL.Path)) {
			http.ServeFileFS(w, r, fsys, "index.html")
			return
		}

		files.ServeHTTP(w, r)
	})
}

func exists(fsys fs.FS, name string) bool {
	_, err := stat(fsys, name)
	return err == nil
}

func isDir(fsys fs.FS, name string) bool {
	info, err := stat(fsys, name)
	return err == nil && info.IsDir()
}

func stat(fsys fs.FS, name string) (fs.FileInfo, error) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name == "" {
		name = "."
	}

	return fs.Stat(fsys, name)
}
