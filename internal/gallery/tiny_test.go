package gallery

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestGridThumbnails(t *testing.T) {
	cfg := fixture(t)
	f, e := os.Create(filepath.Join(cfg.Root, "public", "a.jpg"))
	must(t, e)
	must(t, jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 800, 400)), nil))
	must(t, f.Close())
	g, e := Open(cfg)
	must(t, e)
	must(t, g.Scan())
	drain(t, g, "metadata", "thumb")
	assertGrid := func() {
		t.Helper()
		var photos []struct{ Tiny []byte }
		must(t, json.Unmarshal([]byte(request(t, g.routes(nil), "photos?grid=1")), &photos))
		if len(photos) != 1 {
			t.Fatal(len(photos))
		}
		dim, e := jpeg.DecodeConfig(bytes.NewReader(photos[0].Tiny))
		must(t, e)
		if dim.Width != 64 || dim.Height != 32 {
			t.Fatal(dim)
		}
		full, e := g.photos(url.Values{})
		must(t, e)
		if full[0]["tiny"] != nil {
			t.Fatal("unexpected thumbnail in metadata API")
		}
	}
	assertGrid()
	must(t, os.Remove(g.cache("1", "tiny")))
	must(t, g.write.exec("DELETE FROM settings WHERE key='tiny64'"))
	g.Close()
	// Backfill needs only the cached 480px file, even if the original is offline.
	must(t, os.Remove(filepath.Join(cfg.Root, "public", "a.jpg")))
	g, e = Open(cfg)
	must(t, e)
	defer g.Close()
	queued, e := g.read.query("SELECT target FROM jobs WHERE kind='tiny' AND status='queued'")
	must(t, e)
	if len(queued) != 1 || queued[0].str("target") != "1" {
		t.Fatalf("expected one startup backfill before browsing, got %v", queued)
	}
	rows, e := g.gridPage(context.Background(), url.Values{})
	must(t, e)
	if rows[0]["tiny"] != nil {
		t.Fatal("expected cache miss")
	}
	drain(t, g, "tiny")
	assertGrid()
	// Eviction after the migration should trigger a repair on the next visit.
	must(t, os.Remove(g.cache("1", "tiny")))
	_, e = g.gridPage(context.Background(), url.Values{})
	must(t, e)
	drain(t, g, "tiny")
	assertGrid()
}

func TestGridBrowserCache(t *testing.T) {
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "metadata", "thumb")
	h := g.routes(nil)
	fetch := func(path, tag string, status int) string {
		t.Helper()
		r := httptest.NewRequest("GET", prefix+"photos?"+path, nil)
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		current := w.Header().Get("ETag")
		if w.Code != status || current == "" || w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("Vary") != "Cookie" {
			t.Fatalf("%s: %d %v", path, w.Code, w.Header())
		}
		if status == 304 && (w.Body.Len() != 0 || tag != current) {
			t.Fatal("unexpected response on cache hit")
		}
		if status == 200 && (current == tag || !json.Valid(w.Body.Bytes())) {
			t.Fatal("invalid grid response")
		}
		return current
	}
	for _, path := range []string{"grid=1", "grid=cached&compact=1", "grid=cached"} {
		tag := fetch(path, "", 200)
		fetch(path, tag, 304)
		must(t, g.write.exec("UPDATE files SET description=? WHERE active=1", path))
		next := fetch(path, tag, 200)
		must(t, os.Remove(g.cache("1", "tiny")))
		miss := fetch(path, next, 200)
		must(t, g.backfillTiny(context.Background(), "1"))
		fetch(path, miss, 200)
	}
}
