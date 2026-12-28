package gallery

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCachedThumbSync(t *testing.T) {
	cfg := fixture(t)
	g, err := Open(cfg)
	must(t, err)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "hash", "thumb")
	// No original is required. The inactive asset deliberately has a leftover JPEG.
	must(t, os.Remove(filepath.Join(cfg.Root, "public", "a.jpg")))
	jpeg, err := os.ReadFile(g.cache("1", "thumb"))
	must(t, err)
	must(t, os.WriteFile(g.cache("3", "thumb"), jpeg, 0600))
	must(t, g.write.exec(`INSERT INTO assets(id,live) VALUES(2,1),(3,0);
 INSERT INTO files(path,asset,active) VALUES('missing.jpg',2,1),('old.jpg',3,0);
 DELETE FROM jobs;`))
	h := g.routes(nil)
	call := func(path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, prefix+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d expected %d", path, w.Code, status)
		}
		return w
	}
	list := func(path string) []row {
		t.Helper()
		var rows []row
		must(t, json.Unmarshal(call(path, "", 200).Body.Bytes(), &rows))
		return rows
	}
	single := call("photos/1/cached-thumb", "", 200)
	tag := single.Header().Get("ETag")
	if tag == "" || !bytes.Equal(single.Body.Bytes(), jpeg) {
		t.Fatal("missing cached JPEG")
	}
	call("photos/2/cached-thumb", "", 404)
	call("photos/3/cached-thumb", "", 404)
	page := list("photos/thumb-manifest?limit=1")
	if len(page) != 1 || page[0].str("thumb_etag") != tag || page[0]["tiny"] != nil {
		t.Fatal(page)
	}
	page = list("photos/thumb-manifest?after=1")
	if len(page) != 1 || page[0].str("id") != "2" || page[0]["thumb_etag"] != nil {
		t.Fatal(page)
	}
	call("photos/thumb-manifest?after=-1", "", 400)
	grid := list("photos?grid=cached&id=1")
	if len(grid) != 1 || grid[0].str("tiny") == "" || grid[0].str("thumb_etag") != tag || grid[0]["size"] == nil || len(grid[0].str("hash")) != 64 {
		t.Fatal(grid)
	}
	must(t, os.Remove(g.cache("1", "tiny")))
	if list("photos?grid=cached&id=1")[0]["tiny"] != nil {
		t.Fatal("tiny regenerated")
	}
	compact := list("photos?grid=cached&compact=1&id=1")
	if len(compact) != 1 || compact[0].str("tiny") == "" || compact[0].str("stamp") == "" {
		t.Fatal("missing cached fallback", compact)
	}
	if _, err := os.Stat(g.cache("1", "tiny")); !os.IsNotExist(err) {
		t.Fatal("compact grid regenerated a tiny")
	}
	if rows := list("photos?grid=cached&compact=1&id=2"); len(rows) != 1 || rows[0]["tiny"] != nil {
		t.Fatal("unexpected data on cache miss", rows)
	}
	batch := func(items []thumbRequest, expected []string) {
		t.Helper()
		body, err := json.Marshal(row{"items": items})
		must(t, err)
		w := call("photos/cached-thumbs", string(body), 200)
		typ, params, err := mime.ParseMediaType(w.Header().Get("Content-Type"))
		must(t, err)
		if typ != "multipart/mixed" {
			t.Fatal(typ)
		}
		reader := multipart.NewReader(w.Body, params["boundary"])
		for i, status := range expected {
			part, err := reader.NextPart()
			must(t, err)
			data, err := io.ReadAll(part)
			must(t, err)
			if part.Header.Get("X-Status") != status || part.Header.Get("X-Photo-ID") != strconv.FormatInt(items[i].ID, 10) || part.Header.Get("Content-Length") != strconv.Itoa(len(data)) {
				t.Fatal(part.Header)
			}
			if status == "200" {
				if !bytes.Equal(data, jpeg) || part.Header.Get("ETag") != tag || part.Header.Get("Content-Type") != "image/jpeg" {
					t.Fatal("wrong thumbnail")
				}
			} else if len(data) > 0 {
				t.Fatal("unexpected body")
			}
		}
		if _, err := reader.NextPart(); err != io.EOF {
			t.Fatal("incomplete or extra part", err)
		}
	}
	batch([]thumbRequest{{1, ""}, {2, ""}, {3, ""}, {1, tag}, {1, "old"}, {99, ""}}, []string{"200", "404", "404", "304", "200", "404"})
	items := make([]thumbRequest, 500)
	expected := make([]string, 500)
	for i := range items {
		items[i] = thumbRequest{1, tag}
		expected[i] = "304"
	}
	batch(items, expected)
	for _, body := range []string{`{"items":[]}`, `{"items":[{"id":0}]}`, `{"items":[` + strings.Repeat(`{"id":1},`, 500) + `{"id":1}]}`} {
		call("photos/cached-thumbs", body, 400)
	}
	jobs, err := g.read.query("SELECT * FROM jobs")
	must(t, err)
	if len(jobs) != 0 {
		t.Fatal("cache-only requests created jobs", jobs)
	}
}

func TestThumbManifestLargeCatalogue(t *testing.T) {
	if testing.Short() {
		t.Skip("large synthetic catalogue")
	}
	g, err := Open(fixture(t))
	must(t, err)
	defer g.Close()
	must(t, g.write.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<60000)
 INSERT INTO assets(id,live) SELECT i*2,1 FROM n;
 INSERT INTO files(path,asset,active) SELECT id||'.jpg',id,1 FROM assets;
 INSERT INTO files(path,asset,active) VALUES('duplicate.jpg',2,1);`))
	h := g.routes(nil)
	after := 0
	for page := 0; page < 30; page++ {
		var items []struct{ ID int }
		must(t, json.Unmarshal([]byte(request(t, h, "photos/thumb-manifest?after="+strconv.Itoa(after))), &items))
		if len(items) != 2000 {
			t.Fatal(page, len(items))
		}
		for _, item := range items {
			if item.ID != after+2 {
				t.Fatal("skipped or duplicated ID", item.ID, after)
			}
			after = item.ID
		}
	}
	if strings.TrimSpace(request(t, h, "photos/thumb-manifest?after=120000")) != "[]" {
		t.Fatal("unexpected trailing data")
	}
}
