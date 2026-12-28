package gallery

import (
	"context"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessingFeed(t *testing.T) {
	g, _ := reviewFixture(t)
	must(t, g.Scan())
	must(t, g.write.exec("UPDATE assets SET taken='2026-03-01T10:00:00'"))
	data, err := os.ReadFile(filepath.Join(g.Processing, "phone.jpg"))
	must(t, err)
	for _, p := range []string{"2026-03-02.jpg", "2026-02-01.jpg", "Screenshot_2026-03-03.jpg"} {
		must(t, os.WriteFile(filepath.Join(g.Processing, p), data, 0600))
	}
	q := url.Values{"inbox": {"1"}, "screenshot": {"0"}}
	periods, err := g.timeline(q)
	must(t, err)
	if len(periods) != 3 || periods[0].num("n") != 2 || periods[2]["period"] != nil {
		t.Fatal(periods)
	}
	page := func(query url.Values) []row {
		t.Helper()
		rows, e := g.gridPage(context.Background(), query)
		must(t, e)
		return rows
	}
	rows := page(q)
	if len(rows) != 4 || rows[0].str("path") != "2026-03-02.jpg" || rows[1].num("id") != 1 || rows[3].str("path") != "phone.jpg" {
		t.Fatal(rows)
	}
	target := rows[0]
	if target.num("id") >= 0 {
		t.Fatal(target)
	}
	h := g.routes(nil)
	path := "photos/" + target.str("id")
	if !strings.Contains(request(t, h, path), "2026-03-02.jpg") || !strings.HasPrefix(request(t, h, path+"/thumb"), "\xff\xd8") {
		t.Fatal("inbox viewer")
	}
	if len(page(q)[0]["tiny"].([]byte)) == 0 {
		t.Fatal("missing cached review thumb")
	}
	around := request(t, h, "photos?"+q.Encode()+"&around="+target.str("id"))
	if !strings.Contains(around, target.str("id")) || !strings.Contains(around, `"id":1`) {
		t.Fatal(around)
	}
	q.Set("period", "2026-03")
	q.Set("sort", "oldest")
	q.Set("limit", "1")
	q.Set("offset", "1")
	if r := page(q); len(r) != 1 || r[0].str("path") != target.str("path") {
		t.Fatal(r)
	}
	q = url.Values{"inbox": {"1"}}
	if len(page(q)) != 5 || len(page(nil)) != 1 {
		t.Fatal("feed isolation")
	}
	action := row{"source": "inbox", "path": target["path"], "stamp": target["stamp"], "action": "green"}
	_, err = g.reviewAction(action)
	must(t, err)
	if r := page(q); len(r) != 5 || r[1].str("label") != "green" {
		t.Fatal(r)
	}
	action["action"] = "red"
	_, err = g.reviewAction(action)
	must(t, err)
	if len(page(q)) != 4 {
		t.Fatal("rejected still visible")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", prefix+path+"/thumb", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
