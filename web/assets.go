// Package web embeds the browser UI served by the authenticated HTTP handler.
package web

import (
	"embed"
	"net/http"
)

//go:embed index.html
var index []byte

//go:embed js/*.js css/*.css
var assets embed.FS

// ServeAsset keeps the public URLs independent of the source directories.
// It returns false for API requests.
func ServeAsset(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(index)
	case "/app.js", "/dashboard.js", "/forms.js", "/parameters.js", "/cleanup.js", "/schedules.js", "/history.js", "/history-data.js", "/analysis.js":
		http.ServeFileFS(w, r, assets, "js"+r.URL.Path)
	case "/app.css", "/schedules.css", "/history.css", "/parameters.css", "/analysis.css":
		http.ServeFileFS(w, r, assets, "css"+r.URL.Path)
	default:
		return false
	}
	return true
}
