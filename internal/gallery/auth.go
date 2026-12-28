package gallery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed login.html
var loginPage string

var loginTemplate = template.Must(template.New("login").Parse(loginPage))

const cookieName = "piktjure_session"
const renewalWindow = 30 * 24 * 60 * 60
const sessionSeconds = 365 * 24 * 60 * 60
const requestSeconds = 5 * 60

type sessionCheckKey struct{}

func digest(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func publicOrigin(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || strings.Contains(u.Host, "*") || raw != "https://"+u.Host && raw != "https://"+u.Host+"/" {
		return "", errors.New("public-origin must be an exact HTTPS origin without a path")
	}
	return "https://" + u.Host, nil
}

func (g *Gallery) secure(r *http.Request) bool {
	return r.TLS != nil || g.PublicOrigin == "https://"+r.Host
}

func (g *Gallery) sessionCookie(w http.ResponseWriter, r *http.Request, token string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, Secure: g.secure(r), SameSite: http.SameSiteStrictMode, MaxAge: age})
}

func approve(d *db, code string) error {
	rows, e := d.query(`UPDATE browser_access SET approved=1
 WHERE code=? AND approved=0 AND expires>unixepoch() RETURNING 1`, strings.ToUpper(strings.TrimSpace(code)))
	if e != nil {
		return e
	}
	if len(rows) != 1 {
		return errors.New("unknown, expired or already used browser code")
	}
	return nil
}

func (g *Gallery) Approve(code string) error { return approve(g.write, code) }

// The separate CLI command only touches browser_access. It does not open a
// second gallery, run migrations, or start background jobs.
func ManageAccess(data, code string, revokeAll bool) error {
	path, e := filepath.Abs(filepath.Join(data, "catalogue.sqlite"))
	if e != nil {
		return e
	}
	if _, e = os.Stat(path); e != nil {
		return e
	}
	d, e := connect(path)
	if e != nil {
		return e
	}
	defer d.close()
	if revokeAll {
		return d.exec("DELETE FROM browser_access")
	}
	return approve(d, code)
}

func (g *Gallery) access(token string) (row, error) {
	if token == "" {
		return nil, nil
	}
	rows, e := g.read.query("SELECT code,approved,expires FROM browser_access WHERE digest=? AND expires>unixepoch()", digest(token))
	if e != nil || len(rows) == 0 {
		return nil, e
	}
	return rows[0], nil
}

// Keep approval redirects on this origin and within the gallery.
func galleryReturn(raw string) string {
	u, e := url.ParseRequestURI(raw)
	if e != nil || u.IsAbs() || u.Host != "" || !galleryPath(u.Path) || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	return u.RequestURI()
}

const pairPath = prefix + "session/pair"

func pendingPair(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", "2")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(row{"code": code})
}

func (g *Gallery) requestAccess(w http.ResponseWriter, r *http.Request) {
	token := rand.Text()
	code := rand.Text()[:8]
	var full bool
	e := g.write.tx(func(c conn) error {
		if e := c.exec("DELETE FROM browser_access WHERE expires<=unixepoch()"); e != nil {
			return e
		}
		rows, e := c.query(`INSERT INTO browser_access(digest,code,expires)
   SELECT ?,?,unixepoch()+? WHERE (SELECT count(*) FROM browser_access WHERE code IS NOT NULL)<64
   RETURNING 1`, digest(token), code, requestSeconds)
		full = len(rows) == 0
		return e
	})
	if e != nil {
		http.Error(w, "Cannot request access", 500)
		return
	}
	if full {
		http.Error(w, "Too many pending requests. Try again later.", 429)
		return
	}
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	log.Printf("Browser requesting access from %s. To allow it, type approve followed by the code shown in your browser.", peer)
	g.sessionCookie(w, r, token, requestSeconds)
	if r.URL.Path == pairPath {
		pendingPair(w, code)
		return
	}
	http.Redirect(w, r, galleryReturn(r.URL.Query().Get("next")), http.StatusSeeOther)
}

// Exchange an approved one-time request for a separate session cookie.
func (g *Gallery) redeem(w http.ResponseWriter, r *http.Request, token string) {
	fresh := rand.Text()
	rows, e := g.write.query(`UPDATE browser_access SET digest=?,code=NULL,expires=unixepoch()+?
 WHERE digest=? AND code IS NOT NULL AND approved=1 AND expires>unixepoch() RETURNING 1`,
		digest(fresh), sessionSeconds, digest(token))
	if e != nil {
		http.Error(w, "Cannot complete approval", 500)
		return
	}
	if len(rows) == 1 {
		g.sessionCookie(w, r, fresh, sessionSeconds)
	}
	if r.URL.Path == pairPath {
		if len(rows) != 1 {
			http.Error(w, "Approval expired or already used", 401)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, galleryReturn(r.URL.RequestURI()), http.StatusSeeOther)
}

func validHost(r *http.Request) bool {
	host, _, e := net.SplitHostPort(r.Host)
	if e != nil {
		host = r.Host
	}
	if host == "localhost" || host == "127.0.0.1" || host == "[::1]" || host == "::1" {
		return true
	}
	// Only accept literal addresses matching the connection's destination.
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	return ok && addr.IP.Equal(net.ParseIP(host))
}

func (g *Gallery) Handler(web fs.FS) http.Handler {
	app := g.routes(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https://tile.openstreetmap.org; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if !validHost(r) && g.PublicOrigin != "https://"+r.Host {
			http.Error(w, "invalid host", 403)
			return
		}
		origin := "http://" + r.Host
		if g.secure(r) {
			origin = "https://" + r.Host
		}
		cross := r.Header.Get("Sec-Fetch-Site") == "cross-site"
		if (cross && !(r.Method == "GET" && galleryPath(r.URL.Path) && r.Header.Get("Sec-Fetch-Mode") == "navigate")) || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origin {
			http.Error(w, "invalid origin", 403)
			return
		}

		if r.Method == "GET" && web != nil {
			switch r.URL.Path {
			case "/sw.js", "/resume.js", "/manifest.webmanifest", "/icon-192.png", "/icon-512.png", "/apple-touch-icon.png":
				app.ServeHTTP(w, r)
				return
			}
		}
		token := ""
		if cookie, e := r.Cookie(cookieName); e == nil && !cross {
			token = cookie.Value
		}
		if r.URL.Path == "/logout" && r.Method == "POST" {
			if e := g.write.exec("DELETE FROM browser_access WHERE digest=?", digest(token)); e != nil {
				http.Error(w, "Cannot sign out", 500)
				return
			}
			g.sessionCookie(w, r, "", -1)
			w.Header().Set("Clear-Site-Data", `"cache"`)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		access, e := g.access(token)
		if e != nil {
			http.Error(w, "Access check unavailable", 503)
			return
		}
		if r.Method == "POST" && r.URL.Path == pairPath {
			switch {
			case access == nil:
				g.requestAccess(w, r)
			case access["code"] == nil && access.num("approved") == 1:
				w.WriteHeader(http.StatusNoContent)
			case access.num("approved") == 1:
				g.redeem(w, r, token)
			default:
				pendingPair(w, access.str("code"))
			}
			return
		}
		if r.URL.Path == "/login" && r.Method == "POST" {
			if access == nil {
				g.requestAccess(w, r)
			} else {
				http.Redirect(w, r, "/", http.StatusSeeOther)
			}
			return
		}
		if access == nil || access["code"] != nil || access.num("approved") != 1 {
			if r.Method == "GET" && galleryPath(r.URL.Path) {
				if access.num("approved") == 1 {
					g.redeem(w, r, token)
					return
				}
				w.Header().Set("X-Piktjure-Login", "1")
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_ = loginTemplate.Execute(w, struct{ Code, Next string }{access.str("code"), r.URL.RequestURI()})
				return
			}
			http.Error(w, "Browser approval required", 401)
			return
		}
		if r.Method == "GET" {
			// Renew on foreground visits only. This also upgrades existing
			// 30-day sessions without writing on every thumbnail request.
			if (galleryPath(r.URL.Path) || r.URL.Path == prefix+"session") && access.num("expires") <= time.Now().Unix()+renewalWindow {
				rows, err := g.write.query(`UPDATE browser_access SET expires=unixepoch()+?
                    WHERE digest=? AND approved=1 AND code IS NULL AND expires>unixepoch()
                    RETURNING expires`, sessionSeconds, digest(token))
				if err != nil {
					http.Error(w, "Session renewal unavailable", 503)
					return
				}
				if len(rows) == 0 {
					http.Error(w, "Browser approval required", 401)
					return
				}
				access["expires"] = rows[0].num("expires")
				g.sessionCookie(w, r, token, sessionSeconds)
			}
			w.Header().Set("X-Piktjure-Cache", fmt.Sprintf("%x", digest("offline:" + token)[:16]))
			w.Header().Set("X-Piktjure-Expires", fmt.Sprint(access.num("expires")))
			if r.URL.Path == prefix+"session" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if r.URL.Path == prefix+"events" {
			r = r.WithContext(context.WithValue(r.Context(), sessionCheckKey{}, func() bool {
				access, e := g.access(token)
				return e == nil && access.num("approved") == 1 && access["code"] == nil
			}))
		}
		app.ServeHTTP(w, r)
	})
}
