package gallery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func syncFixture(t *testing.T) (*Gallery, http.Handler, string, string) {
	g, err := Open(fixture(t))
	must(t, err)
	t.Cleanup(g.Close)
	must(t, g.Scan())
	drain(t, g, "hash", "album")
	must(t, g.write.exec("INSERT INTO browser_access(digest,approved,expires) VALUES(?,1,unixepoch()+5000)", digest("test-sync")))
	must(t, g.write.exec(`UPDATE assets SET camera='X-T3',make='FUJIFILM',exif='exclude-canary';
 INSERT INTO faces(id,asset,box,name,confirmed,embedding) VALUES(22,1,'[0,0,1,1]','Sam',0,'exclude-canary');
 INSERT INTO notes VALUES(1,'apple-photos','caption');
 INSERT INTO saved VALUES('saved','q=old');
 INSERT INTO assets(id,live,hash) VALUES(2,0,'exclude-canary');
 INSERT INTO files(path,asset,active) VALUES('exclude-canary',2,0);
 INSERT INTO notes VALUES(2,'manual','exclude-canary');
 INSERT INTO faces(id,asset,box,name) VALUES(23,2,'[]','exclude-canary');
 UPDATE albums SET meta='{"collect":["trip"],"other":"exclude-canary"}' WHERE path='public';`))
	rows, err := g.read.query("SELECT hash FROM assets WHERE id=1")
	must(t, err)
	return g, g.Handler(nil), filepath.Base(g.Cache), rows[0].str("hash")
}
func syncCall(h http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://localhost/api/v1/sync/"+path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: cookieName, Value: "test-sync"})
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestCatalogueSnapshot(t *testing.T) {
	g, h, library, _ := syncFixture(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "check.sqlite")
	must(t, g.buildSnapshot(context.Background(), path))
	db, err := sql.Open("sqlite", path)
	must(t, err)
	defer db.Close()
	for query, want := range map[string]string{
		"PRAGMA integrity_check": "ok", "PRAGMA user_version": "1",
		"SELECT id FROM library":                                              library,
		"SELECT dedicated FROM assets":                                        "1",
		"SELECT count(*) FROM files":                                          "1",
		"SELECT count(*) FROM faces":                                          "1",
		"SELECT count(*) FROM notes":                                          "1",
		"SELECT count(*) FROM assets":                                         "1",
		"SELECT collect FROM albums WHERE path='public'":                      `["trip"]`,
		"SELECT count||':'||cover FROM albums WHERE path=''":                  "1:1",
		"SELECT count(*) FROM sqlite_schema WHERE type IN ('trigger','view')": "0",
		"SELECT group_concat(name) FROM (SELECT name FROM sqlite_schema WHERE type='table' ORDER BY name)": "albums,assets,faces,files,library,notes,saved",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s got %q want %q err %v", query, got, want, err)
		}
	}
	w := syncCall(h, "GET", "catalogue.sqlite", "")
	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(w.Body.Bytes()))
	if w.Code != 200 || tag != w.Header().Get("ETag") || bytes.Contains(w.Body.Bytes(), []byte("exclude-canary")) {
		t.Fatal("invalid snapshot", w.Code)
	}
	raw, err := os.ReadFile(path)
	must(t, err)
	if !bytes.Equal(raw, w.Body.Bytes()) {
		t.Fatal("snapshot bytes changed")
	}
	must(t, g.write.exec("UPDATE settings SET value='ignored' WHERE key='paused'"))
	if next := syncCall(h, "GET", "catalogue.sqlite", "", "If-None-Match", tag); next.Code != 304 || next.Body.Len() != 0 {
		t.Fatal(next.Code)
	}
	must(t, g.write.exec("UPDATE saved SET query='changed'"))
	if next := syncCall(h, "GET", "catalogue.sqlite", "", "If-None-Match", tag); next.Code != 200 || next.Header().Get("ETag") == tag {
		t.Fatal(next.Code)
	}
}
func TestSyncEdit(t *testing.T) {
	g, h, lib, hash := syncFixture(t)
	for _, method := range []string{"GET", "PUT"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "http://localhost/api/v1/sync/catalogue.sqlite", nil))
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	note := row{"hash": hash, "library": lib, "value": "first"}
	put := func(path string, data row, tag string, want int) {
		t.Helper()
		b, err := json.Marshal(data)
		must(t, err)
		headers := []string{"Origin", "http://localhost"}
		if tag == "*" {
			headers = append(headers, "If-None-Match", "*")
		} else if tag != "" {
			headers = append(headers, "If-Match", tag)
		}
		w := syncCall(h, "PUT", path, string(b), headers...)
		if w.Code != want {
			t.Fatalf("%s got %d want %d %s", path, w.Code, want, w.Body.String())
		}
	}
	if w := syncCall(h, "PUT", "notes/1", "{}"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	put("notes/1", note, "", 428)
	put("notes/1", note, "*", 204)
	put("notes/1", note, "*", 204)
	note["value"] = "second"
	put("notes/1", note, "*", 412)
	put("notes/1", note, valueTag("first"), 204)
	note["library"] = "wrong"
	put("notes/1", note, valueTag("second"), 409)
	note["library"] = lib
	note["hash"] = strings.Repeat("0", 64)
	put("notes/1", note, valueTag("second"), 409)
	face := row{"library": lib, "hash": hash, "box": "[]", "value": "Alex"}
	put("faces/22", face, valueTag("0\nSam"), 409)
	face["box"] = "[0,0,1,1]"
	put("faces/22", face, valueTag("1\nSam"), 412)
	put("faces/22", face, valueTag("0\nSam"), 204)
	put("faces/22", face, valueTag("0\nSam"), 204)
	face["value"] = "third"
	put("faces/22", face, valueTag("0\nSam"), 412)
	saved := row{"library": lib, "name": "new", "value": "q=hello"}
	target := "saved/" + fmt.Sprintf("%x", digest("new"))
	put(target, saved, "*", 204)
	saved["name"] = "other"
	put(target, saved, "*", 409)
	results := make(chan int, 2)
	for _, value := range []string{"a", "b"} {
		go func() {
			data, _ := json.Marshal(row{"library": lib, "name": "new", "value": value})
			results <- syncCall(h, "PUT", target, string(data), "Origin", "http://localhost", "If-Match", valueTag("q=hello")).Code
		}()
	}
	a, b := <-results, <-results
	if min(a, b) != 204 || max(a, b) != 412 {
		t.Fatal(a, b)
	}
	rows, err := g.read.query("SELECT text FROM notes WHERE source='apple-photos'")
	must(t, err)
	if rows[0].str("text") != "caption" {
		t.Fatal(rows)
	}
}

func TestSyncLargeCatalogue(t *testing.T) {
	if testing.Short() {
		t.Skip("synthetic library")
	}
	g, err := Open(fixture(t))
	must(t, err)
	defer g.Close()
	must(t, g.write.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<60000)
 INSERT INTO assets(id,live,hash,taken) SELECT i,1,printf('%064x',i),'2026-01-01' FROM n;
 INSERT INTO albums(path,parent,active) VALUES('','',1);
 INSERT INTO files(path,folder,asset,active) SELECT id||'.jpg','',id,1 FROM assets;`))
	path := filepath.Join(t.TempDir(), "export.sqlite")
	start := time.Now()
	must(t, g.buildSnapshot(context.Background(), path))
	elapsed := time.Since(start)
	info, err := os.Stat(path)
	must(t, err)
	t.Logf("60,000 synthetic assets: %d bytes, export only %s", info.Size(), elapsed)
	db, err := sql.Open("sqlite", path)
	must(t, err)
	defer db.Close()
	var count int
	must(t, db.QueryRow("SELECT count FROM albums WHERE path=''").Scan(&count))
	if count != 60000 {
		t.Fatal(count)
	}
}
