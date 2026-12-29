package web

import (
	"crypto/rand"
	"encoding/json"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

// Keep the login page self-contained. No dashboard scripts, translation
// catalogs or application data need to be accessible before authentication.
var loginPage = template.Must(template.ParseFS(assets, "login.html"))
var loginMessages = loadLoginMessages()

func loadLoginMessages() map[string]map[string]string {
	messages := make(map[string]map[string]string)
	files, err := fs.Glob(assets, "locales/*.json")
	if err != nil {
		panic(err)
	}
	for _, file := range files {
		data, err := assets.ReadFile(file)
		if err != nil {
			panic(err)
		}
		var catalog struct {
			Login map[string]string
			Nav   map[string]string
		}
		if err := json.Unmarshal(data, &catalog); err != nil {
			panic(err)
		}
		lang := strings.TrimSuffix(strings.TrimPrefix(file, "locales/"), ".json")
		catalog.Login["language"] = catalog.Nav["language"]
		catalog.Login["auto"] = catalog.Nav["auto"]
		messages[lang] = catalog.Login
	}
	return messages
}

func Login(w http.ResponseWriter, status int, remember bool) {
	nonce := rand.Text()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	w.WriteHeader(status)
	loginPage.Execute(w, struct {
		Nonce    string
		Status   int
		Remember bool
		Messages map[string]map[string]string
	}{nonce, status, remember, loginMessages})
}
