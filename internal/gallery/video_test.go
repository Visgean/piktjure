package gallery

import (
	"context"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMovieWorkflow(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, e := exec.LookPath(name); e != nil {
			t.Skip(e)
		}
	}
	cfg := fixture(t)
	cfg.Processing = t.TempDir()
	filename := filepath.Join(cfg.Root, "phone.MOV")
	output, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=8:d=1", "-f", "lavfi", "-i", "anullsrc=d=1", "-c:a", "aac", "-c:v", "libx264", "-metadata", "creation_time=2025-03-01T04:05:06Z", "-metadata", "location=+50.12+014.500/", filename).CombinedOutput()
	if e != nil {
		t.Fatal(e, string(output))
	}
	before, e := os.Stat(filename)
	must(t, e)
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "metadata", "thumb", "preview", "hash")
	q := url.Values{"media": {"video"}}
	rows, e := g.photos(q)
	must(t, e)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	m := rows[0]
	id := m.str("id")
	if m.str("codec") != "h264" || m.str("taken") != "2025-03-01T04:05:06" || m.num("width") != 320 || m["lat"] == nil || m["duration"] == nil {
		t.Fatal(m)
	}
	h := g.routes(nil)
	if !strings.Contains(request(t, h, "photos/"+id+"/exif"), "Codec") {
		t.Fatal("missing tags")
	}
	if !strings.Contains(request(t, h, "photos?media=video&grid=1"), "duration") {
		t.Fatal("no duration")
	}
	for _, kind := range []string{"thumb", "preview"} {
		_, e = jpeg.DecodeConfig(strings.NewReader(request(t, h, "photos/"+id+"/"+kind)))
		must(t, e)
	}
	get := func(query string, code int) {
		req := httptest.NewRequest("GET", prefix+"photos/"+id+"/video"+query, nil)
		req.Header.Set("Range", "bytes=0-63")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code || code == 206 && w.Body.Len() != 64 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	get("", 206)
	resolve := func(expected string) {
		req := httptest.NewRequest("HEAD", prefix+"photos/"+id+"/video?vw=896&vh=512", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Header().Get("X-Piktjure-Stream") != expected {
			t.Fatal(w.Header())
		}
	}
	resolve("original")
	get("?compatible=1", 202)
	drain(t, g, "transcode")
	get("?compatible=1", 206)
	f, e := os.Open(g.variant(id, 1920, true))
	must(t, e)
	defer f.Close()
	v, e := probeMovie(context.Background(), f)
	must(t, e)
	if v.raw.str("Codec") != "h264" || v.w != 320 || v.raw.str("Audio") != "aac" {
		t.Fatal(v)
	}
	for range 3 {
		request(t, h, "viewport", `{"id":`+id+`,"width":896,"height":512}`)
	}
	drain(t, g, "rendition")
	get("?vw=896&vh=512", 206)
	resolve("960")
	get("?stream=960", 206)
	raw, e := os.ReadFile(filename)
	must(t, e)
	if request(t, h, "photos/"+id+"/video?stream=original") != string(raw) {
		t.Fatal("stream changed during playback")
	}
	_, e = os.Stat(g.variant(id, 960, true))
	must(t, e)
	must(t, os.Link(filename, filepath.Join(cfg.Processing, "inbox.mov")))
	list, e := g.reviewList("inbox")
	must(t, e)
	item := list["items"].([]row)[0]
	base := "review/image?path=inbox.mov&stamp=" + item.str("stamp")
	if item.str("media") != "video" || item.num("width") != 320 || item.num("height") != 180 || item["duration"] != m["duration"] || item.str("taken") != m.str("taken") {
		t.Fatal(item)
	}
	cached := "review/cached-thumb?path=inbox.mov&stamp=" + item.str("stamp")
	if request(t, h, cached) != request(t, h, "photos/"+id+"/thumb") {
		t.Fatal("did not reuse indexed poster")
	}
	poster := request(t, h, base)
	if request(t, h, cached+"&play=1") != poster {
		t.Fatal("missing review poster")
	}
	_, e = jpeg.DecodeConfig(strings.NewReader(poster))
	must(t, e)
	if len(request(t, h, base+"&play=1&compatible=1")) == 0 {
		t.Fatal("empty review video")
	}
	after, e := os.Stat(filename)
	must(t, e)
	if stamp(before) != stamp(after) {
		t.Fatal("changed original")
	}
	must(t, g.write.exec("INSERT INTO assets DEFAULT VALUES"))
	must(t, g.write.exec("INSERT INTO files(path,folder,asset,active) VALUES('phone.heic','',1234,1)"))
	other, e := g.livePair(m.num("id"))
	must(t, e)
	if other != 1234 {
		t.Fatal(other)
	}
}
func TestViewports(t *testing.T) {
	cfg := fixture(t)
	f, e := os.Create(filepath.Join(cfg.Root, "public/a.jpg"))
	must(t, e)
	must(t, jpeg.Encode(f, image.NewGray(image.Rect(0, 0, 2400, 1600)), nil))
	must(t, f.Close())
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "metadata")
	h := g.routes(nil)
	for i := 1; i <= 3; i++ {
		request(t, h, "viewport", `{"id":1,"width":940,"height":700}`)
		rows, e := g.read.query("SELECT * FROM jobs WHERE kind='rendition'")
		must(t, e)
		if (len(rows) > 0) != (i == 3) {
			t.Fatal(i, rows)
		}
	}
	drain(t, g, "rendition")
	b := request(t, h, "photos/1/preview?vw=960&vh=704")
	d, e := jpeg.DecodeConfig(strings.NewReader(b))
	must(t, e)
	if d.Width != 960 {
		t.Fatal(d)
	}
	if !strings.Contains(request(t, h, "viewports"), `"views":3`) {
		t.Fatal("missing counters")
	}
}

func TestRenditionLimits(t *testing.T) {
	if fitEdge(2000, 4000, 1600, 900) != 960 || fitEdge(4000, 2000, 1600, 900) != 1600 {
		t.Fatal("wrong aspect fit")
	}
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	for i, n := range []int{3, 5, 4} {
		for range n {
			_, e = g.recordView(row{"id": 1, "width": float64((i + 1) * 640), "height": float64(1080)})
			must(t, e)
		}
	}
	profiles, e := topViews(g.read.c)
	must(t, e)
	if len(profiles) != 2 || profiles[0].num("views") != 5 || profiles[1].num("views") != 4 {
		t.Fatal(profiles)
	}
	for _, name := range []string{g.variant("1", 960, true), g.variant("1", 1280, false), g.cache("1", "preview")} {
		must(t, os.WriteFile(name, []byte("test"), 0600))
	}
	must(t, g.trimTo(0))
	if _, e = os.Stat(g.variant("1", 960, true)); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	_, e = os.Stat(g.cache("1", "preview"))
	must(t, e)
}
