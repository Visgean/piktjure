package gallery

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func fixture(t *testing.T) Config {
	cfg := Config{Root: t.TempDir(), Data: t.TempDir(), Cache: t.TempDir()}
	must(t, os.MkdirAll(filepath.Join(cfg.Root, "public", "_test"), 0755))
	p := filepath.Join(cfg.Root, "public", "a.jpg")
	f, e := os.Create(p)
	must(t, e)
	must(t, jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 60, 30)), nil))
	must(t, f.Close())
	for name, data := range map[string]string{"album.yaml": "cover: a.jpg\nphoto_order: [a.jpg]\nphotos:\n  a.jpg:\n    description: Sunset in Praha\n", "alt.yaml": "a.jpg: Bright light", "_test/info.md": "---\ncollect:\n  model: X-T3\n---\nA gear page"} {
		must(t, os.WriteFile(filepath.Join(cfg.Root, "public", name), []byte(data), 0444))
	}
	return cfg
}
func drain(t *testing.T, g *Gallery, kinds ...string) {
	t.Helper()
	for _, k := range kinds {
		for {
			worked, e := sampleJob(g, k)
			must(t, e)
			if !worked {
				break
			}
		}
	}
	r, e := g.read.query("SELECT * FROM jobs WHERE error<>''")
	must(t, e)
	if len(r) != 0 {
		t.Fatal(r)
	}
}
func request(t *testing.T, h http.Handler, path string, body ...string) string {
	t.Helper()
	method := "GET"
	if len(body) > 0 {
		method = "POST"
	}
	r := httptest.NewRequest(method, "http://localhost/api/v1/"+path, strings.NewReader(strings.Join(body, "")))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code >= 300 {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	return w.Body.String()
}
func TestWorkflow(t *testing.T) {
	cfg := fixture(t)
	p := filepath.Join(cfg.Root, "public", "a.jpg")
	original, _ := os.ReadFile(p)
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "metadata", "album", "category", "thumb", "hash")
	h := g.routes(nil)
	get := func(path string) string { return request(t, h, path) }
	for _, url := range []string{"photos?q=Praha", "photos?public=true&category=landscape", "photos?folder=public", "photos?q=bright", "photos?gps=0"} {
		if !strings.Contains(get(url), "Sunset in Praha") {
			t.Fatal(url, get(url))
		}
	}
	request(t, h, "annotations", `{"id":1,"text":"Charles Bridge"}`)
	if !strings.Contains(get("photos?q=bridge"), "a.jpg") {
		t.Fatal("FTS")
	}
	if len(get("photos/1/thumbnail")) == 0 || get("photos/1/original") != string(original) {
		t.Fatal("media")
	}
	get("photos/1/preview")
	drain(t, g, "preview")
	if len(get("photos/1/preview")) == 0 {
		t.Fatal("missing preview")
	}
	for _, p := range []string{"albums", "facets", "index/status", "photos/1/exif", "photos/1", "people", "saved"} {
		if !json.Valid([]byte(get(p))) {
			t.Fatal(p)
		}
	}
	must(t, g.write.exec("UPDATE assets SET taken='2019-01-02',camera='X-T3',lens='XF35mmF2 R WR',lat=50,lon=14 WHERE id=1"))
	must(t, g.write.exec("INSERT INTO geo VALUES(1,50,50,14,14)"))
	for _, p := range []string{"photos?camera=X-T3&lens=XF35mmF2&year=2019", "photos?folder=public%2F_test", "map?bbox=13,49,15,51", "photos?bbox=13,49,15,51"} {
		if !strings.Contains(get(p), "\"id\":1") {
			t.Fatal(p, get(p))
		}
	}
	if strings.TrimSpace(get("map?bbox=1,2,3,4")) != "[]" {
		t.Fatal("bounds")
	}
	private := filepath.Join(cfg.Root, "copy.jpg")
	must(t, os.WriteFile(private, original, 0444))
	must(t, g.Scan())
	drain(t, g, "hash", "album")
	if strings.Count(get("photos"), "\"id\"") != 1 || !strings.Contains(get("photos?public=false"), "copy.jpg") {
		t.Fatal(get("photos"))
	}
	must(t, os.Remove(p))
	must(t, os.Rename(private, filepath.Join(cfg.Root, "new.jpg")))
	must(t, g.Scan())
	drain(t, g, "hash", "album")
	if !strings.Contains(get("photos?q=bridge"), "new.jpg") || strings.Contains(get("photos?public=true"), "jpg") {
		t.Fatal(get("photos/1"))
	}
	after, _ := os.ReadFile(filepath.Join(cfg.Root, "new.jpg"))
	if string(after) != string(original) {
		t.Fatal("modified original")
	}
	must(t, os.Remove(filepath.Join(cfg.Root, "new.jpg")))
	if g.Scan() == nil || !strings.Contains(get("photos"), "new.jpg") {
		t.Fatal("unavailable library")
	}
}
func TestRecovery(t *testing.T) {
	cfg := fixture(t)
	g, e := Open(cfg)
	must(t, e)
	must(t, g.Scan())
	must(t, g.write.exec("UPDATE jobs SET status='running' WHERE kind='hash'"))
	request(t, g.routes(nil), "jobs/pause", "{}")
	g.Close()
	g, e = Open(cfg)
	must(t, e)
	defer g.Close()
	if !g.paused.Load() {
		t.Fatal("pause lost")
	}
	h := g.routes(nil)
	request(t, h, "jobs/resume", "{}")
	drain(t, g, "hash")
	request(t, h, "analysis", `{"id":1,"model":"test","embedding":[1,2],"faces":[{"box":[0,0,10,10],"embedding":[1,0]}]}`)
	request(t, h, "faces/name", `{"id":1,"name":"Ada"}`)
	if !strings.Contains(request(t, h, "photos?person=Ada"), "a.jpg") {
		t.Fatal("missing person")
	}
	request(t, h, "saved", `{"name":"test","query":"q=hello"}`)
	if !strings.Contains(request(t, h, "saved"), "hello") {
		t.Fatal("missing collection")
	}
	request(t, h, "jobs/cancel", `{"kind":"thumb"}`)
	request(t, h, "jobs/reprocess", `{"kind":"thumb"}`)
	drain(t, g, "thumb")
	cfg.Data = filepath.Join(cfg.Root, "unsafe")
	if _, e = Open(cfg); e == nil {
		t.Error("allowed state in library")
	}
	for _, p := range []string{"/api/v1/photos/../../etc/passwd", "/api/v1/photos/0/original", "/api/v1/photos/1/../original"} {
		r := httptest.NewRequest("GET", "http://localhost"+p, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == 200 {
			t.Error("traversal")
		}
	}
}
func TestScale(t *testing.T) {
	count, _ := strconv.Atoi(os.Getenv("PIKTJURE_SCALE"))
	if count <= 0 {
		t.Skip("set PIKTJURE_SCALE")
	}
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	must(t, g.write.c.script(fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<%d)
 INSERT INTO assets(id,taken,camera,lens,category) SELECT i,printf('%%d-01-01',2010+i%%15),'Cam'||(i%%7),'Lens'||(i%%9),'landscape' FROM n;
 INSERT INTO files(path,asset,folder,public,active) SELECT id||'.jpg',id,'',id%%2,1 FROM assets;
 INSERT INTO albums(path,parent,active) VALUES('','',1);ANALYZE;`, count)))
	for _, path := range []string{"photos", "photos?year=2019&camera=Cam2", "photos?lens=Lens2", "facets", "facets?year=2019&camera=Cam2", "folders"} {
		h := g.routes(nil)
		request(t, h, path)
		samples := []time.Duration{}
		n := 20
		if path == "folders" {
			n = 1
		}
		for range n {
			now := time.Now()
			res := request(t, h, path)
			samples = append(samples, time.Since(now))
			if !json.Valid([]byte(res)) || len(res) < 4 {
				t.Fatal(path, res)
			}
		}
		slices.Sort(samples)
		t.Log(path, "warm p95", samples[(n*95-1)/100])

	}
}
func TestWorkers(t *testing.T) {
	cfg := fixture(t)
	cfg.Workers = 1
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	must(t, g.Start(ctx))
	h := g.routes(nil)
	wait := func(path string, test func(string) bool) {
		timeout := time.Now().Add(25 * time.Second)
		for time.Now().Before(timeout) {
			res := request(t, h, path)
			if test(res) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("timeout", path, request(t, h, "index/status"))
	}
	wait("photos", func(s string) bool {
		return strings.Contains(s, "\"thumb\":1") && strings.Contains(s, "Praha") && strings.Contains(s, "landscape")
	})
	must(t, os.WriteFile(filepath.Join(cfg.Root, "bad.jpg"), []byte("not an image"), 0644))
	g.Trigger()
	wait("index/status", func(s string) bool { return strings.Contains(s, "bad.jpg") })
}
func TestFaceAndSimilarity(t *testing.T) {
	cfg := fixture(t)
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "hash")
	must(t, g.write.exec("INSERT INTO assets(hash) VALUES('second')"))
	must(t, g.write.exec("INSERT INTO files(path,asset,active) VALUES('test',2,1)"))
	h := g.routes(nil)
	for _, id := range []int{1, 2} {
		request(t, h, "analysis", fmt.Sprintf(`{"id":%d,"model":"test","embedding":[1,2],"labels":"train","faces":[{"box":[0,0,1,1],"embedding":[0.9,0.3]}]}`, id))
	}
	request(t, h, "faces/name", `{"id":1,"name":"Ada"}`)
	for _, path := range []string{"photos?person=Ada", "photos?q=train", "similar?id=1"} {
		if !strings.Contains(request(t, h, path), "\"id\":2") {
			t.Fatal(path)
		}
	}
	request(t, h, "faces/name", `{"id":2,"name":"Bob"}`)
	if strings.Contains(request(t, h, "photos?person=Ada"), "\"id\":2") {
		t.Fatal("manual name ignored")
	}
}

// Exercise selected decoder stages without launching a full library import.
// TestWorkers and the River integration suite exercise the real scheduler.
func sampleJob(g *Gallery, kind string) (bool, error) {
	rows, e := g.read.query("SELECT target FROM jobs WHERE kind=? AND status='queued' LIMIT 1", kind)
	if e != nil || len(rows) == 0 {
		return false, e
	}
	id := rows[0].str("target")
	save, e := g.process(context.Background(), kind, id)
	if e != nil {
		return false, e
	}
	return true, g.write.tx(func(c conn) error {
		if save != nil {
			if e := save(c); e != nil {
				return e
			}
		}
		return c.exec("UPDATE jobs SET status='done' WHERE kind=? AND target=?", kind, id)
	})
}
