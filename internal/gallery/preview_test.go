package gallery

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewCacheAndBackfill(t *testing.T) {
	cfg := fixture(t)
	f, e := os.Create(filepath.Join(cfg.Root, "public", "a.jpg"))
	must(t, e)
	must(t, jpeg.Encode(f, image.NewGray(image.Rect(0, 0, 2304, 1152)), nil))
	must(t, f.Close())
	g, e := Open(cfg)
	must(t, e)
	must(t, g.Scan())
	check := func(priority int64) {
		t.Helper()
		rows, e := g.read.query("SELECT priority,status FROM jobs WHERE kind='preview' AND target='1'")
		must(t, e)
		if len(rows) != 1 || rows[0].num("priority") != priority || rows[0].str("status") != "queued" {
			t.Fatal(rows)
		}
	}
	check(0)
	// Simulate a pre-backfill library.
	must(t, g.write.exec("DELETE FROM jobs WHERE kind='preview'"))
	g.Close()
	g, e = Open(cfg)
	must(t, e)
	defer g.Close()
	check(0)
	h := g.routes(nil)
	get := func(kind, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", prefix+"photos/1/"+kind, nil)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	miss := get("preview", "")
	if miss.Code != 202 || miss.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(miss.Code, miss.Header())
	}
	check(100)
	drain(t, g, "preview", "thumb")
	for _, kind := range []string{"thumb", "cached-thumb", "preview"} {
		response := get(kind, "")
		freshness := "private, max-age=86400"
		if kind == "preview" {
			freshness = "private, max-age=300"
		}
		headers := response.Header()
		if response.Code != 200 || headers.Get("Vary") != "Cookie" || !strings.Contains(headers.Get("Cache-Control"), freshness) || headers.Get("ETag") == "" {
			t.Fatal(response.Code, headers)
		}
		if kind == "preview" {
			size, e := jpeg.DecodeConfig(bytes.NewReader(response.Body.Bytes()))
			must(t, e)
			if size.Width != 2048 || size.Height != 1024 {
				t.Fatal(size)
			}
		}
		cached := get(kind, headers.Get("ETag"))
		if cached.Code != 304 || cached.Body.Len() != 0 {
			t.Fatal(cached.Code)
		}
	}
	inline := get("original?inline=1", "")
	if inline.Header().Get("Cache-Control") != "no-store" || inline.Header().Get("Content-Disposition") != "inline" || !bytes.Equal(inline.Body.Bytes(), get("original", "").Body.Bytes()) {
		t.Fatal("expected unchanged original JPEG", inline.Header())
	}
}

func TestPreviewPriorityLanes(t *testing.T) {
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	for i := 1; i <= 12; i++ {
		must(t, enqueue(g.write.c, "preview", i, 0))
	}
	ctx := context.Background()
	must(t, g.dispatch(ctx))
	must(t, g.requestImage(ctx, "preview", 12))
	must(t, g.dispatch(ctx))
	rows, e := g.read.query("SELECT count(*) n,sum(priority>=100) urgent FROM jobs WHERE kind='preview' AND river_id IS NOT NULL")
	must(t, e)
	if rows[0].num("n") != int64(g.Workers-1) || rows[0].num("urgent") != 1 {
		t.Fatal(rows)
	}
}

func TestViewerNeighbors(t *testing.T) {
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	must(t, g.write.c.script(`
 WITH RECURSIVE seq(id) AS (SELECT 1 UNION ALL SELECT id+1 FROM seq WHERE id<12)
 INSERT INTO assets(id,taken,camera) SELECT id,CASE WHEN id<>12 THEN printf('2024-01-%02d',id) END,CASE WHEN id%2=0 THEN 'X' END FROM seq;
 INSERT INTO files(asset,path,folder,public,active,pos) SELECT id,printf('file%02d.jpg',id),'',0,1,13-id FROM assets;
 `))
	h := g.routes(nil)
	for _, tc := range []struct {
		query string
		ids   []int
		start int
	}{
		{"around=6&offset=5", []int{9, 8, 7, 6, 5, 4, 3}, 2},
		{"around=6&offset=0", []int{9, 8, 7, 6, 5, 4, 3}, 2},
		{"around=6&sort=oldest", []int{3, 4, 5, 6, 7, 8, 9}, 2},
		{"around=12&sort=oldest", []int{9, 10, 11, 12}, 8},
		{"around=11&offset=0", []int{11, 10, 9, 8}, 0},
		{"around=8&camera=X", []int{10, 8, 6, 4, 2}, 0},
		{"around=7&camera=X", nil, 0},
		{"around=6&folder=", []int{9, 8, 7, 6, 5, 4, 3}, 3},
		{"around=6&q=file", []int{9, 8, 7, 6, 5, 4, 3}, 2},
	} {
		var rows []struct{ ID, Idx int }
		must(t, json.Unmarshal([]byte(request(t, h, "photos?"+tc.query)), &rows))
		if len(rows) != len(tc.ids) {
			t.Fatalf("%s: %v", tc.query, rows)
		}
		for i, id := range tc.ids {
			if rows[i].ID != id || rows[i].Idx != i+tc.start {
				t.Fatalf("%s: %v", tc.query, rows)
			}
		}
	}
}

func TestZoomUsesLargestEmbeddedRender(t *testing.T) {
	cfg := fixture(t)
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	f, e := os.CreateTemp(t.TempDir(), "photo-*.raf")
	must(t, e)
	defer f.Close()
	for _, width := range []int{160, 2450, 640} {
		must(t, jpeg.Encode(f, image.NewGray(image.Rect(0, 0, width, 150)), nil))
	}
	info, e := f.Stat()
	must(t, e)
	_, e = f.Seek(0, 0)
	must(t, e)
	w := httptest.NewRecorder()
	must(t, g.fullPhoto(w, httptest.NewRequest("GET", "/", nil), f, info))
	cfgJPEG, e := jpeg.DecodeConfig(w.Body)
	must(t, e)
	if cfgJPEG.Width != 2450 || cfgJPEG.Height != 150 {
		t.Fatal(cfgJPEG)
	}
}
