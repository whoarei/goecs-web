// Package web embeds the browser UI served by the authenticated HTTP handler.
package web

import (
	"embed"
	"html/template"
	"net/http"
	"path"
	"strings"
)

//go:embed index.html
var index []byte

var dashboard = template.Must(template.New("dashboard").Parse(string(index)))

//go:embed login.html js/*.js css/*.css locales/*.json vendor/i18next.min.js vendor/i18next.LICENSE
var assets embed.FS

// ServeAsset keeps the public URLs independent of the source directories.
// It returns false for API requests.
func ServeAsset(w http.ResponseWriter, r *http.Request, requireLogin bool) bool {
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		dashboard.Execute(w, requireLogin)
	case "/i18next.min.js", "/i18next.LICENSE":
		http.ServeFileFS(w, r, assets, "vendor"+r.URL.Path)
	case "/i18n.js", "/app.js", "/dashboard.js", "/forms.js", "/parameters.js", "/cleanup.js", "/schedules.js", "/calendar.js", "/history.js", "/history-data.js", "/bandwidth.js", "/analysis.js":
		http.ServeFileFS(w, r, assets, "js"+r.URL.Path)
	case "/librespeed.js":
		http.ServeFileFS(w, r, assets, "js/librespeed.js")
	case "/librespeed.css":
		http.ServeFileFS(w, r, assets, "css/librespeed.css")
	case "/app.css", "/schedules.css", "/history.css", "/parameters.css", "/analysis.css":
		http.ServeFileFS(w, r, assets, "css"+r.URL.Path)
	default:
		if ok, _ := path.Match("/locales/*.json", r.URL.Path); !ok {
			return false
		}
		http.ServeFileFS(w, r, assets, strings.TrimPrefix(r.URL.Path, "/"))
	}
	return true
}
