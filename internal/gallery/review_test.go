package gallery

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reviewFixture(t *testing.T) (*Gallery, row) {
	cfg := fixture(t)
	cfg.Processing = filepath.Join(t.TempDir(), "Cargas de cámara")
	must(t, os.Mkdir(cfg.Processing, 0755))
	data, e := os.ReadFile(filepath.Join(cfg.Root, "public/a.jpg"))
	must(t, e)
	must(t, os.WriteFile(filepath.Join(cfg.Processing, "phone.jpg"), data, 0644))
	g, e := Open(cfg)
	must(t, e)
	t.Cleanup(g.Close)
	list, e := g.reviewList("")
	must(t, e)
	a := list["items"].([]row)[0]
	a["source"] = "inbox"
	return g, a
}
func dueReview(t *testing.T, g *Gallery, id any) row {
	must(t, g.write.exec("UPDATE review SET due=unixepoch()-1 WHERE id=?", id))
	must(t, g.reviewSweep(context.Background()))
	rows, e := g.read.query("SELECT * FROM review WHERE id=?", id)
	must(t, e)
	if len(rows) == 0 {
		return nil
	}
	return rows[0]
}
func TestPhoneReview(t *testing.T) {
	g, a := reviewFixture(t)
	thumb := request(t, g.routes(nil), "review/image?path=phone.jpg&stamp="+a.str("stamp"))
	a["action"] = "green"
	mark, e := g.reviewAction(a)
	must(t, e)
	dst := filepath.Join(g.Root, "2026/phone/12/phone.jpg")
	must(t, os.MkdirAll(filepath.Dir(dst), 0755))
	must(t, os.WriteFile(dst, []byte("existing"), 0644))
	file := row{"action": "file", "month": "2026-12", "id": mark["id"]}
	if _, e = g.reviewAction(file); e == nil {
		t.Fatal("overwrote destination")
	}
	b, e := os.ReadFile(dst)
	must(t, e)
	if string(b) != "existing" {
		t.Fatal("lost file")
	}
	must(t, os.Remove(dst))
	_, e = g.reviewAction(file)
	must(t, e)
	_, e = os.Stat(dst)
	must(t, e)
	_, e = g.reviewAction(row{"action": "undo", "id": mark["id"]})
	must(t, e)
	a["action"] = "red"
	mark, e = g.reviewAction(a)
	must(t, e)
	must(t, g.reviewSweep(context.Background()))
	_, e = os.Stat(filepath.Join(g.Processing, "phone.jpg"))
	must(t, e)
	trash := dueReview(t, g, mark["id"])
	if trash.str("state") != "trash" || trash.num("due") < time.Now().Add(retention-time.Minute).Unix() {
		t.Fatal(trash)
	}
	if request(t, g.routes(nil), "review/cached-thumb?id="+mark.str("id")) != thumb {
		t.Fatal("lost cache after trash move")
	}
	must(t, g.Scan())
	paths, e := g.read.query("SELECT * FROM files WHERE path LIKE '.piktjure-trash/%'")
	must(t, e)
	if len(paths) != 0 {
		t.Fatal(paths)
	}
	name := filepath.Join(g.Root, trash.str("target"))
	_, e = os.Stat(name)
	must(t, e)
	if dueReview(t, g, mark["id"]) != nil {
		t.Fatal("did not purge")
	}
	if _, err := os.Stat(g.reviewCache(a.str("stamp"))); !os.IsNotExist(err) {
		t.Fatal("review thumbnail remained after purge")
	}
	if _, e = os.Stat(name); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestGalleryReview(t *testing.T) {
	g, _ := reviewFixture(t)
	must(t, g.Scan())
	rows, e := g.read.query("SELECT path,stamp,asset FROM files WHERE active=1")
	must(t, e)
	a := rows[0]
	a["action"] = "red"
	mark, e := g.reviewAction(a)
	must(t, e)
	trash := dueReview(t, g, mark["id"])
	if trash.str("state") != "trash" {
		t.Fatal(trash)
	}
	_, e = g.reviewAction(row{"action": "undo", "id": mark["id"]})
	must(t, e)
	rows, e = g.read.query("SELECT asset FROM files WHERE active=1")
	must(t, e)
	if len(rows) != 1 || rows[0]["asset"] != a["asset"] {
		t.Fatal(rows)
	}
	mark, e = g.reviewAction(a)
	must(t, e)
	trash = dueReview(t, g, mark["id"])
	name := filepath.Join(g.Root, trash.str("target"))
	must(t, os.WriteFile(name, []byte("replacement"), 0644))
	if dueReview(t, g, mark["id"]).str("error") == "" {
		t.Fatal("replacement purged")
	}
	_, e = os.Stat(name)
	must(t, e)
}
func TestReviewRecovery(t *testing.T) {
	g, a := reviewFixture(t)
	a["action"] = "red"
	r, e := g.reviewAction(a)
	must(t, e)
	path := filepath.Join(g.Processing, a.str("path"))
	f, e := os.Open(path)
	must(t, e)
	sum, e := hashReview(f)
	must(t, e)
	f.Close()
	dest := trashName(r)
	must(t, os.Mkdir(filepath.Join(g.Root, trashDir), 0700))
	must(t, g.write.exec("INSERT INTO review_moves VALUES(?,'trash',?,?)", r["id"], dest, sum))
	must(t, os.Rename(path, filepath.Join(g.Root, dest)))
	must(t, g.reviewSweep(context.Background()))
	list, e := g.reviewList("trash")
	must(t, e)
	if list["items"].([]row)[0].str("state") != "trash" {
		t.Fatal(list)
	}
	_, e = g.reviewAction(row{"action": "undo", "id": r["id"]})
	must(t, e)
	_, e = os.Stat(path)
	must(t, e)
	for _, p := range []string{"../phone.jpg", "/phone.jpg", "album.yaml", "x/phone.jpg"} {
		a["path"] = p
		if _, e = g.reviewAction(a); e == nil {
			t.Fatal(p)
		}
	}
	must(t, os.Symlink(path, filepath.Join(g.Processing, "link.jpg")))
	a["path"] = "link.jpg"
	if _, e = g.reviewAction(a); e == nil {
		t.Fatal("followed symlink")
	}
	if !strings.Contains(request(t, g.routes(nil), "review"), "phone.jpg") {
		t.Fatal("missing listing")
	}
}

func TestReviewAPI(t *testing.T) {
	g, a := reviewFixture(t)
	h := g.routes(nil)
	must(t, g.Scan())
	image := request(t, h, "review/image?path=phone.jpg&stamp="+a.str("stamp"))
	if !strings.HasPrefix(image, "\xff\xd8") {
		t.Fatal("missing review JPEG")
	}
	original, err := os.ReadFile(filepath.Join(g.Processing, "phone.jpg"))
	must(t, err)
	if full := request(t, h, "review/image?path=phone.jpg&inline=1&stamp="+a.str("stamp")); full != string(original) {
		t.Fatal("review zoom did not serve original")
	}
	files, e := g.read.query("SELECT path,stamp,asset FROM files WHERE active=1")
	must(t, e)
	file := files[0]
	for _, label := range []string{"red", "green", "clear"} {
		file["action"] = label
		data, e := json.Marshal(file)
		must(t, e)
		request(t, h, "review", string(data))
		expected := label
		if label == "clear" {
			expected = ""
		}
		rows, e := g.gridPage(context.Background(), nil)
		must(t, e)
		if len(rows) != 1 || rows[0].str("label") != expected {
			t.Fatal(rows)
		}
		var detail struct{ Locations []row }
		must(t, json.Unmarshal([]byte(request(t, h, "photos/"+file.str("asset"))), &detail))
		if len(detail.Locations) != 1 || detail.Locations[0].str("label") != expected {
			t.Fatal(detail)
		}
	}
}
