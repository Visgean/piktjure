package gallery

import (
	"net/url"
	"slices"
	"testing"
)

func TestTimeline(t *testing.T) {
	cfg := fixture(t)
	g, e := Open(cfg)
	must(t, e)
	must(t, g.write.c.script(`
 INSERT INTO assets(id,taken,source,camera) VALUES
 (1,'2030-10-10','mtime','X-T3'),(2,'2019-01-07','DateTimeOriginal','X-T3'),
 (3,'2019-01-02','DateTimeDigitized','X-T3'),(4,'2020-01-02','DateTime','Other'),(5,NULL,NULL,'Other');
 INSERT INTO files(path,folder,asset,public,active) SELECT id||'.jpg','',id,0,1 FROM assets;
 INSERT INTO files(path,folder,asset,public,active) VALUES('public/2.jpg','public',2,1,1);
 PRAGMA user_version=1;`))
	g.Close()
	g, e = Open(cfg)
	must(t, e)
	defer g.Close()
	for _, tc := range []struct {
		q   string
		ids []int64
	}{
		{"", []int64{4, 2, 3, 5, 1}}, {"sort=oldest", []int64{3, 2, 4, 1, 5}},
		{"camera=X-T3", []int64{2, 3, 1}}, {"public=true", []int64{2}},
		{"period=undated", []int64{5, 1}}, {"year=2030", nil}, {"period=2019-01", []int64{2, 3}},
		{"from=2018-01-01", []int64{4, 2, 3}}, {"folder=", []int64{4, 2, 3, 5, 1}},
	} {
		q, _ := url.ParseQuery(tc.q)
		rows, e := g.photos(q)
		must(t, e)
		var ids []int64
		for _, r := range rows {
			ids = append(ids, r.num("id"))
			if r.num("id") == 1 && r["taken"] != nil {
				t.Error("legacy date was retained")
			}
		}
		if !slices.Equal(ids, tc.ids) {
			t.Errorf("%s: %v vs %v", tc.q, ids, tc.ids)
		}
		periods, e := g.timeline(q)
		must(t, e)
		var n int64
		for i, r := range periods {
			n += r.num("n")
			if r["period"] == nil && i != len(periods)-1 {
				t.Error("undated section out of order")
			}
		}
		if n != int64(len(ids)) {
			t.Errorf("count %d vs %d", n, len(ids))
		}
		if tc.q == "" && (len(periods) != 3 || periods[1].num("n") != 2 || periods[2]["period"] != nil) {
			t.Error(periods)
		}
	}
	for _, raw := range []row{{}, {"DateTimeOriginal": "0000:00:00 00:00:00"}} {
		a, e := metadata(raw, 1, 1)
		must(t, e)
		if a["taken"] != nil || a["source"] != nil {
			t.Fatal(a)
		}
	}
}

func TestDisplayPreferences(t *testing.T) {
	cfg := fixture(t)
	g, e := Open(cfg)
	must(t, e)
	legacy := `{"direction":"oldest","mode":"Months","theme":"Light","zoom":36}`
	must(t, g.write.exec("INSERT OR REPLACE INTO settings VALUES('display',?)", legacy))
	defaults, e := g.display()
	must(t, e)
	if defaults["hideScreenshots"] != true || defaults["theme"] != "Light" || defaults["scrollSpeed"] != 2.5 {
		t.Fatal(defaults)
	}
	prefs := `{"direction":"oldest","hideScreenshots":false,"mode":"Months","scrollSpeed":4,"theme":"Light","zoom":36}`
	request(t, g.routes(nil), "display", prefs)
	request(t, g.routes(nil), "display", legacy)
	for _, p := range []row{
		{"direction": "oldest", "mode": "Months", "theme": "Light", "zoom": float64(0)},
		{"direction": "oldest", "mode": "Months", "theme": "Light", "zoom": float64(36), "hideScreenshots": "false"},
		{"direction": "oldest", "mode": "Months", "theme": "bad", "zoom": float64(36)},
	} {
		if _, e = g.saveDisplay(p); e == nil {
			t.Fatal("accepted invalid settings")
		}
	}
	g.Close()
	g, e = Open(cfg)
	must(t, e)
	defer g.Close()
	if got := request(t, g.routes(nil), "display"); got != prefs+"\n" {
		t.Fatal(got)
	}
}

func TestDisplayZoomBounds(t *testing.T) {
	g, err := Open(fixture(t))
	must(t, err)
	defer g.Close()
	for _, zoom := range []float64{17, 18, 22, 35.5, 36, 330, 331} {
		_, err = g.saveDisplay(row{"zoom": zoom, "theme": "System", "mode": "All Photos", "direction": "newest"})
		valid := zoom >= 18 && zoom <= 330 && zoom == float64(int(zoom))
		if (err == nil) != valid {
			t.Fatalf("zoom %v: %v", zoom, err)
		}
	}
	paths := specification()["paths"].(row)
	op := paths["/display"].(row)["post"].(row)
	schema := op["requestBody"].(row)["content"].(row)["application/json"].(row)["schema"].(row)
	zoom := schema["properties"].(row)["zoom"].(row)
	if zoom["minimum"] != 18 || zoom["maximum"] != 330 {
		t.Fatal(zoom)
	}
}
