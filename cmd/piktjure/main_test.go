package main

import (
	"net/http/httptest"
	"piktjure/internal/gallery"
	"piktjure/web"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedApp(t *testing.T) {
	files := web.Files()
	if _, e := files.Open("index.html"); e != nil {
		t.Skip("run make build to test web bundle")
	}
	g, e := gallery.Open(gallery.Config{Root: t.TempDir(), Data: t.TempDir(), Cache: t.TempDir()})
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	h := g.Handler(files)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest("POST", "http://127.0.0.1:8028/login", nil))
	if response.Code != 303 {
		t.Fatal(response.Code)
	}
	cookie := response.Result().Cookies()[0]
	visit := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8028/", nil)
		req.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	match := regexp.MustCompile("<code>([A-Z2-7]{8})</code>").FindStringSubmatch(visit().Body.String())
	if len(match) != 2 {
		t.Fatal("missing approval code")
	}
	if e = g.Approve(match[1]); e != nil {
		t.Fatal(e)
	}
	cookie = visit().Result().Cookies()[0]
	get := func(path string) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "http://127.0.0.1:8028"+path, nil)
		req.AddCookie(cookie)
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	index := get("/")
	if !strings.Contains(index, "Piktjure") {
		t.Fatal("missing app")
	}
	for _, m := range regexp.MustCompile(`(?:href|src)="(/[^"]+)"`).FindAllStringSubmatch(index, -1) {
		if len(get(m[1])) == 0 {
			t.Fatal(m[1])
		}
	}
	get("/api/v1/openapi.json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://untrusted.invalid/api/v1/photos", nil))
	if w.Code != 403 {
		t.Fatal("invalid Host accepted")
	}
}
