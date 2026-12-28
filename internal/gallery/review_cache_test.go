package gallery

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewCachedThumb(t *testing.T) {
	g, item := reviewFixture(t)
	h := g.routes(nil)
	check := func(query string, status int) string {
		t.Helper()
		r := httptest.NewRequest("GET", prefix+"review/cached-thumb?"+query, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || status == 200 && w.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatalf("status %d headers %v", w.Code, w.Header())
		}
		return w.Body.String()
	}
	if !strings.Contains(request(t, h, "openapi.json"), "review/cached-thumb") {
		t.Fatal("missing OpenAPI operation")
	}
	query := "path=phone.jpg&stamp=" + item.str("stamp")
	cache := g.reviewCache(item.str("stamp"))
	must(t, g.write.exec("DELETE FROM jobs"))
	check(query, 404)
	check(query+"&inline=1&large=1&play=1", 404)
	check("id=4567", 404)
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("cache-only miss wrote derivative")
	}
	jobs, err := g.read.query("SELECT * FROM jobs")
	must(t, err)
	if len(jobs) != 0 {
		t.Fatal("unexpected jobs")
	}
	thumb := request(t, h, "review/image?"+query)
	before, err := os.Stat(cache)
	must(t, err)
	if check(query+"&inline=1", 200) != thumb || request(t, h, "review/image?"+query) != thumb {
		t.Fatal("JPEG mismatch")
	}
	after, err := os.Stat(cache)
	must(t, err)
	if !os.SameFile(before, after) {
		t.Fatal("regenerated thumb")
	}
	item["action"] = "green"
	mark, err := g.reviewAction(item)
	must(t, err)
	if check("id="+mark.str("id"), 200) != thumb {
		t.Fatal("id lookup")
	}
	must(t, os.WriteFile(filepath.Join(g.Processing, "phone.jpg"), []byte("replacement"), 0600))
	check(query, 404)
	check("id="+mark.str("id"), 404)
}

func TestReviewEmbeddedJPEG(t *testing.T) {
	g, _ := reviewFixture(t)
	var buf bytes.Buffer
	must(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil))
	data := make([]byte, 44)
	copy(data, "II*\x00")
	le := binary.LittleEndian
	le.PutUint32(data[4:], 8)
	le.PutUint32(data[10:], 14)
	le.PutUint16(data[14:], 2)
	for i, v := range []int{44, buf.Len()} {
		entry := data[16+i*12:]
		le.PutUint16(entry, uint16(0x201+i))
		le.PutUint16(entry[2:], 4)
		le.PutUint32(entry[4:], 1)
		le.PutUint32(entry[8:], uint32(v))
	}
	data = append(data, buf.Bytes()...)
	segment := append([]byte("\xff\xe1\x00\x00Exif\x00\x00"), data...)
	binary.BigEndian.PutUint16(segment[2:], uint16(len(segment)-2))
	orig, err := os.ReadFile(filepath.Join(g.Processing, "phone.jpg"))
	must(t, err)
	name := "Screenshot_2026-03-01_12-34-56.jpg"
	must(t, os.WriteFile(filepath.Join(g.Processing, name), append(append(orig[:2:2], segment...), orig[2:]...), 0600))
	list, err := g.reviewList("inbox")
	must(t, err)
	item := list["items"].([]row)[0]
	if item.str("taken") != "2026-03-01T12:34:56" || item["screenshot"] != 1 || item.num("size") <= 0 || item.str("media") != "photo" {
		t.Fatal(item)
	}
	got := request(t, g.routes(nil), "review/cached-thumb?path="+name+"&stamp="+item.str("stamp"))
	if got != buf.String() {
		t.Fatal("expected only the embedded JPEG")
	}
	if _, err := os.Stat(g.reviewCache(item.str("stamp"))); !os.IsNotExist(err) {
		t.Fatal("embedded read populated cache")
	}
	for i := range data {
		if exifThumbnail(data[:i]) != nil {
			t.Fatal("truncated thumbnail")
		}
	}
	le.PutUint32(data[24:], 0xffffffff)
	if exifThumbnail(data) != nil {
		t.Fatal("invalid offset")
	}
}
