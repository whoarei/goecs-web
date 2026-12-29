package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"sync"
	"time"

	"goecs-web/web"
)

const (
	sessionFile = ".goecs-sessions"
	sessionTTL  = 30 * 24 * time.Hour
	maxSessions = 128
)

// Only digests and absolute deadlines are persisted. Session changes don't
// touch the measurement index or take the scheduler's lock.
type sessionStore struct {
	mu      sync.Mutex
	expires map[string]int64
}

func (s *sessionStore) load() error {
	data, err := os.ReadFile(sessionFile)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &s.expires)
}

// Bind each random ID to this account and host. Rotating either credential
// invalidates outstanding cookies without storing a password verifier.
func sessionKey(r *http.Request, id string) string {
	mac := hmac.New(sha256.New, []byte(os.Getenv("WEB_PASSWORD")))
	mac.Write([]byte(loginName() + "\x00" + r.Host + "\x00" + id))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *sessionStore) valid(key string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expires[key] > now.Unix()
}

// Rotate the caller's ID on login and remove just that ID on logout. Commit
// to disk first so a failed write never reports a successful revocation.
func (s *sessionStore) replace(old, next string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.expires[old]; !found && next == "" {
		return nil
	}
	updated := make(map[string]int64)
	var oldest string
	for key, end := range s.expires {
		if key != old && end > now.Unix() {
			updated[key] = end
			if oldest == "" || end < updated[oldest] {
				oldest = key
			}
		}
	}
	if next != "" {
		if len(updated) >= maxSessions {
			delete(updated, oldest)
		}
		updated[next] = now.Add(sessionTTL).Unix()
	}
	data, err := json.Marshal(updated)
	if err != nil {
		return err
	}
	const temp = sessionFile + ".tmp"
	defer os.Remove(temp)
	if err := os.WriteFile(temp, data, 0600); err != nil {
		return err
	}
	if err := os.Rename(temp, sessionFile); err != nil {
		return err
	}
	s.expires = updated
	return nil
}

func sessionCookie(r *http.Request) *http.Cookie {
	// The HTTPS reverse proxy overwrites X-Forwarded-Proto. Direct HTTP is
	// also supported for localhost and SSH tunnels, with a separate name.
	c := &http.Cookie{Name: "goecs_session", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		c.Name = "__Host-goecs_session"
		c.Secure = true
	}
	return c
}

func (s *sessionStore) authorize(w http.ResponseWriter, r *http.Request) bool {
	now := time.Now()
	c := sessionCookie(r)
	var old string
	if prev, err := r.Cookie(c.Name); err == nil {
		old = sessionKey(r, prev.Value)
	}
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if r.URL.Path == "/login" || r.URL.Path == "/logout" {
		switch {
		case r.Method == http.MethodPost:
			s.change(w, r, c, old, now)
		case read && r.URL.Path == "/login" && !s.valid(old, now):
			web.Login(w, http.StatusOK, true)
		case read && r.URL.Path == "/login":
			http.Redirect(w, r, "/", http.StatusSeeOther)
		default:
			http.Error(w, "post_required", http.StatusMethodNotAllowed)
		}
		return false
	}
	if s.valid(old, now) {
		return true
	}
	if read && r.URL.Path == "/" {
		web.Login(w, http.StatusOK, true)
	} else {
		http.Error(w, "login_required", http.StatusUnauthorized)
	}
	return false
}

func (s *sessionStore) change(w http.ResponseWriter, r *http.Request, c *http.Cookie, old string, now time.Time) {
	var next string
	if r.URL.Path == "/login" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.ParseForm() != nil {
			http.Error(w, "invalid_form", http.StatusBadRequest)
			return
		}
		remember := r.PostForm.Get("remember") == "1"
		ok := subtle.ConstantTimeCompare([]byte(r.PostForm.Get("password")), []byte(os.Getenv("WEB_PASSWORD")))
		if ok != 1 || r.PostForm.Get("username") != loginName() {
			web.Login(w, http.StatusUnauthorized, remember)
			return
		}
		c.Value = rand.Text()
		next = sessionKey(r, c.Value)
		if remember {
			c.MaxAge = int(sessionTTL.Seconds())
			c.Expires = now.Add(sessionTTL)
		}
	} else {
		c.MaxAge = -1
		c.Expires = time.Unix(1, 0)
	}
	if err := s.replace(old, next, now); err != nil {
		web.Login(w, http.StatusInternalServerError, false)
		return
	}
	http.SetCookie(w, c)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
