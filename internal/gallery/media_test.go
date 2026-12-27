package gallery

import (
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeMedia(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cfg := fixture(t)
	filename := filepath.Join(cfg.Root, "public", "a.jpg")
	jpg, e := os.ReadFile(filename)
	must(t, e)
	// A TIFF IFD with model, orientation, and a nested lens tag.
	data := make([]byte, 96)
	copy(data, "II*\x00")
	b := binary.LittleEndian
	b.PutUint32(data[4:], 8)
	b.PutUint16(data[8:], 3)
	entry := func(i int, id, kind uint16, n, value uint32) {
		b.PutUint16(data[i:], id)
		b.PutUint16(data[i+2:], kind)
		b.PutUint32(data[i+4:], n)
		b.PutUint32(data[i+8:], value)
	}
	entry(10, 0x110, 2, 6, 50)
	copy(data[50:], "X-T3")
	entry(22, 0x112, 3, 1, 6)
	entry(34, 0x8769, 4, 1, 56)
	b.PutUint16(data[56:], 1)
	entry(58, 0xa434, 2, 21, 74)
	copy(data[74:], "Fujinon XF35mmF2")
	segment := append([]byte("Exif\x00\x00"), data...)
	photo := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(2 + len(segment))}, segment...)
	photo = append(photo, jpg[2:]...)
	must(t, os.WriteFile(filename, photo, 0644))
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "metadata", "album", "thumb", "hash", "category")
	found, e := g.read.query("SELECT * FROM assets")
	must(t, e)
	p := found[0]
	if p.str("camera") != "X-T3" || p.str("lens") != "XF35mmF2" || p.str("category") != "portrait" || p.num("height") != 60 {
		t.Fatal(p)
	}
	f, e := os.Open(g.cache("1", "thumb"))
	must(t, e)
	defer f.Close()
	dim, _, e := image.DecodeConfig(f)
	must(t, e)
	if dim.Width != 30 || dim.Height != 60 {
		t.Fatal(dim)
	}
	after, e := os.ReadFile(filename)
	must(t, e)
	if string(after) != string(photo) {
		t.Fatal("original changed")
	}
}

func TestMetadata(t *testing.T) {
	fields := row{"GPSInfo": row{"GPSLatitude": []any{50, 30, 0}, "GPSLatitudeRef": "N", "GPSLongitude": []any{3, 15, 0}, "GPSLongitudeRef": "W"}, "DateTimeOriginal": "2019:01:02 03:04:05"}
	result, e := metadata(fields, 100, 200)
	must(t, e)
	if result["lat"] != 50.5 || result["lon"] != -3.25 || result["taken"] != "2019-01-02T03:04:05" {
		t.Fatal(result)
	}
}
func TestOrientation(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range 6 {
		im.SetRGBA(i%3, i/3, color.RGBA{R: byte('a' + i), A: 255})
	}
	for i, want := range []string{"abcdef", "cbafed", "fedcba", "defabc", "adbecf", "daebfc", "fcebda", "cfbead"} {
		im2 := orient(im, i+1)
		got := ""
		for j := 0; j < len(im2.Pix); j += 4 {
			got += string(im2.Pix[j])
		}
		if got != want {
			t.Errorf("%d: %s vs %s", i+1, got, want)
		}
	}
}
func TestAlbumImport(t *testing.T) {
	r, e := parseAlbum(row{"info.md": "---\r\ncollect:\r\n  lens: [one, two]\r\n---\r\nBody", "album.yaml": "secret: true\nphotos:\n  a.jpg:\n    description: >-\n      On the\n      train\n"})
	must(t, e)
	m := asRow(r["meta"])
	if r["info"] != "Body" || m["secret"] != true || len(list(asRow(m["collect"])["lens"])) != 2 || asRow(asRow(m["photos"])["a.jpg"]).str("description") != "On the train" {
		t.Fatal(r)
	}
	if _, e = parseAlbum(row{"album.yaml": "photo_order: not-a-list"}); e == nil {
		t.Fatal("malformed order accepted")
	}
}
func FuzzEXIF(f *testing.F) {
	f.Add([]byte("II*\x00\x08\x00\x00\x00\x01\x00"))
	f.Add([]byte("MM\x00*\xff\xff\xff\xff"))
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = metadata(readExif(b), 10, 10) })
}
func TestLibraryFormats(t *testing.T) {
	root := os.Getenv("PIKTJURE_TEST_ROOT")
	if root == "" {
		t.Skip("set PIKTJURE_TEST_ROOT")
	}
	seen := map[string]bool{}
	must(t, filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if seen[ext] || !strings.Contains("|.jpg|.jpeg|.png|.gif|.webp|.heic|.dng|.raf|", "|"+ext+"|") {
			return nil
		}
		seen[ext] = true
		file, e := os.Open(p)
		must(t, e)
		defer file.Close()
		m, e := openMedia(file, true)
		if e != nil {
			t.Error(ext, e)
			return nil
		}
		result, e := m.render(context.Background(), 480)
		if e != nil {
			t.Error(ext, e)
			return nil
		}
		t.Log(ext, m.w, m.h, result.Bounds(), len(m.raw), "tags")
		return nil
	}))
}

func TestPublicCameraMetadata(t *testing.T) {
	root := os.Getenv("PIKTJURE_TEST_ROOT")
	if root == "" {
		t.Skip("set PIKTJURE_TEST_ROOT")
	}
	public := filepath.Join(root, "public")
	if _, e := os.Stat(public); os.IsNotExist(e) {
		t.Skip("no public subtree")
	}
	var count, xt3, withGPS, withLens, withDate, failed int
	must(t, filepath.WalkDir(public, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		ext := strings.ToLower(filepath.Ext(p))
		if !d.Type().IsRegular() || ext != ".jpg" && ext != ".jpeg" {
			return nil
		}
		count++
		file, e := os.Open(p)
		if e != nil {
			return e
		}
		m, e := openMedia(file, false)
		file.Close()
		if e != nil {
			failed++
			return nil
		}
		a, e := metadata(m.raw, m.w, m.h)
		if e != nil {
			return e
		}
		if a.str("camera") == "X-T3" {
			xt3++
		}
		if a.str("lens") != "" {
			withLens++
		}
		if a["lat"] != nil && a["lon"] != nil {
			withGPS++
		}
		if a["taken"] != nil {
			withDate++
		}
		return nil
	}))
	t.Logf("public JPEGs %d, X-T3 %d, GPS %d, lens %d, capture date %d, unreadable %d", count, xt3, withGPS, withLens, withDate, failed)
}
