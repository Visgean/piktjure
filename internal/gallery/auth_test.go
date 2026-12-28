package gallery

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestNetworkApproval(t *testing.T) {
	cfg := fixture(t)
	g, e := Open(cfg)
	must(t, e)
	const origin = "http://100.89.151.107:8028"
	files := fstest.MapFS{"index.html": {Data: []byte("private app")}, "main.js": {Data: []byte("private javascript")}}
	h := g.Handler(files)
	var cookie *http.Cookie
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("100.89.151.107"), Port: 8028}))
		if method == "POST" {
			req.Header.Set("Origin", origin)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s got %d expected %d", method, path, w.Code, status)
		}
		return w
	}
	entry := call("GET", "/", "", 200)
	if csp := entry.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "img-src 'self' data: https://tile.openstreetmap.org;") || strings.Count(csp, "https:") != 1 {
		t.Fatalf("unexpected external content policy %q", csp)
	}
	if !strings.Contains(entry.Body.String(), "Request access") {
		t.Fatal("missing request form")
	}
	for _, path := range []string{"/api/v1/session", "/main.js", "/api/v1/photos", "/api/v1/photos/1/original", "/api/v1/events", "/api/v1/photos/1/exif", "/revision.json"} {
		call("GET", path, "", 401)
	}
	call("POST", "/api/v1/jobs/pause", "", 401)
	call("POST", "/approve", "", 401)
	const deep = "/folders/Public/Summer%20trip?year=2023"
	if !strings.Contains(call("GET", deep, "", 200).Body.String(), "/login?next=") {
		t.Fatal("missing deep link login")
	}
	request := call("POST", "/login?next="+url.QueryEscape(deep), "", 303)
	if request.Header().Get("Location") != deep {
		t.Fatal("lost destination during request")
	}
	pending := request.Result().Cookies()[0]
	cookie = pending
	call("GET", "/api/v1/session", "", 401)
	call("GET", "/api/v1/photos", "", 401)
	access, e := g.access(cookie.Value)
	must(t, e)
	code := access.str("code")
	if len(code) != 8 || !strings.Contains(call("GET", "/", "", 200).Body.String(), code) {
		t.Fatal("missing code")
	}
	if g.Approve("invalid") == nil {
		t.Fatal("invalid code accepted")
	}
	must(t, ManageAccess(cfg.Data, strings.ToLower(code), false))
	if g.Approve(code) == nil {
		t.Fatal("code used twice")
	}
	call("GET", "/api/v1/photos", "", 401)
	redeemed := call("GET", deep, "", 303)
	if redeemed.Header().Get("Location") != deep {
		t.Fatal("lost destination after approval")
	}
	approved := redeemed.Result().Cookies()[0]
	call("GET", "/api/v1/photos", "", 401)
	cookie = approved
	if approved.MaxAge != 365*24*60*60 {
		t.Fatal("expected a one-year session")
	}
	must(t, g.write.exec("UPDATE browser_access SET expires=unixepoch()+? WHERE digest=?", renewalWindow, digest(cookie.Value)))
	if len(call("GET", "/main.js", "", 200).Result().Cookies()) != 0 {
		t.Fatal("asset renewed session")
	}
	renewed := call("GET", "/photos", "", 200)
	saved, err := g.access(cookie.Value)
	must(t, err)
	cookies := renewed.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != cookie.Value || cookies[0].MaxAge != sessionSeconds || saved.num("expires") < time.Now().Unix()+sessionSeconds-5 || renewed.Header().Get("X-Piktjure-Expires") != strconv.FormatInt(saved.num("expires"), 10) {
		t.Fatal("legacy approval failed to renew")
	}
	probe := call("GET", "/api/v1/session", "", 204)
	if key := probe.Header().Get("X-Piktjure-Cache"); len(key) != 32 || key == cookie.Value || probe.Header().Get("X-Piktjure-Expires") == "" || len(probe.Result().Cookies()) != 0 {
		t.Fatal("missing or unsafe session probe")
	}
	g.Close()
	g, e = Open(cfg)
	must(t, e)
	defer g.Close()
	h = g.Handler(files)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != sessionSeconds {
		t.Fatal("unsafe cookie settings")
	}
	if call("GET", "/", "", 200).Body.String() != "private app" {
		t.Fatal("missing gallery")
	}
	call("GET", "/api/v1/photos", "", 200)
	for _, path := range []string{deep, "/photos", "/photos/123?year=2023", "/folders", "/folders/public/50%25%20%23", "/settings", "/cameras", "/map", "/public", "/screenshots", "/equipment", "/collections", "/tasks", "/people"} {
		if call("GET", path, "", 200).Body.String() != "private app" {
			t.Fatalf("missing gallery at %s", path)
		}
	}
	call("GET", "/photos/missing.js", "", 404)
	call("GET", "/assets/missing.js", "", 404)
	call("GET", "/main.js", "", 200)
	for _, host := range []string{"127.0.0.1", "unrelated.invalid"} {
		req := httptest.NewRequest("POST", "http://"+host+"/logout", nil)
		req.AddCookie(cookie)
		req.Header.Set("Origin", "http://untrusted.invalid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatalf("%s returned %d", host, w.Code)
		}
	}
	call("GET", "/api/v1/photos", "", 200)
	call("POST", "/logout", "", 303)
	call("GET", "/api/v1/photos", "", 401)

	cookie = nil
	cookie = call("POST", "/login", "", 303).Result().Cookies()[0]
	access, e = g.access(cookie.Value)
	must(t, e)
	must(t, g.write.exec("UPDATE browser_access SET expires=0"))
	if g.Approve(access.str("code")) == nil {
		t.Fatal("approved expired code")
	}
	cookie = call("POST", "/login", "", 303).Result().Cookies()[0]
	access, e = g.access(cookie.Value)
	must(t, e)
	must(t, g.Approve(access.str("code")))
	cookie = call("GET", "/", "", 303).Result().Cookies()[0]
	call("GET", "/main.js", "", 200)
	must(t, ManageAccess(cfg.Data, "", true))
	call("GET", "/main.js", "", 401)
}

func TestGalleryReturn(t *testing.T) {
	for _, path := range []string{"//host/photos", "https://host/photos", "/api/v1/events", "/logout", "/\\host", "/photos/0", "/photos/abc"} {
		if galleryReturn(path) != "/" {
			t.Fatalf("unexpected return to %s", path)
		}
	}
}

func TestHomeScreenProxy(t *testing.T) {
	for _, bad := range []string{"http://photos.example", "https://*.example", "https://user@photos.example", "https://photos.example/path", "https://photos.example?query"} {
		if _, err := publicOrigin(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	cfg := fixture(t)
	cfg.PublicOrigin = "https://photos.example/"
	g, err := Open(cfg)
	must(t, err)
	defer g.Close()
	files := fstest.MapFS{}
	for _, path := range []string{"sw.js", "resume.js", "manifest.webmanifest", "apple-touch-icon.png", "icon-192.png", "icon-512.png"} {
		files[path] = &fstest.MapFile{Data: []byte("asset")}
	}
	h := g.Handler(files)
	request := func(method, path, origin string, status int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://photos.example"+path, nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s got %d", method, path, w.Code)
		}
		return w
	}
	for path := range files {
		request("GET", "/"+path, "", 200)
	}
	login := request("GET", "/photos/5", "", 200)
	if !strings.Contains(login.Body.String(), "/resume.js") || login.Header().Get("X-Piktjure-Login") != "1" {
		t.Fatal("missing resume check")
	}
	request("GET", "/api/v1/session", "", 401)
	request("POST", "/login", "http://photos.example", 403)
	request("POST", "/login", "https://other.example", 403)
	if !request("POST", "/login", "https://photos.example", 303).Result().Cookies()[0].Secure {
		t.Fatal("insecure proxy cookie")
	}
}
