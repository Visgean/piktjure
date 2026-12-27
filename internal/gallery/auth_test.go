package gallery

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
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
	if !strings.Contains(call("GET", "/", "", 200).Body.String(), "Request access") {
		t.Fatal("missing request form")
	}
	for _, path := range []string{"/main.js", "/api/v1/photos", "/api/v1/photos/1/original", "/api/v1/events", "/api/v1/photos/1/exif", "/revision.json"} {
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
