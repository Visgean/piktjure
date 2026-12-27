package gallery

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaceHistory(t *testing.T) {
	cfg := fixture(t)
	cfg.Cities = filepath.Join(t.TempDir(), "cities.csv")
	must(t, os.WriteFile(cfg.Cities, []byte("lat,lon,name,admin1,admin2,cc\n50,14,Práha,Bohemia,,CZ\n48,16,Vienna,East,,AT\n"), 0600))
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.write.c.script(`
 INSERT INTO assets(id,taken,lat,lon) VALUES
 (1,'2020-03-01T10:00:00',NULL,NULL),
 (2,'2020-03-02T10:00:00',50.02,14.01),
 (3,'2020-03-02T12:00:00',NULL,NULL),
 (4,'2020-03-02T15:00:00',48.01,16.01),
 (5,'2020-03-06T01:00:00',NULL,NULL),
 (6,NULL,50,14),(7,NULL,NULL,NULL),
 (8,'2020-04-04T20:00:00',50,14);
 INSERT INTO files(path,asset,active,public,folder) SELECT id||'.jpg',id,1,0,'' FROM assets;
 INSERT INTO geo SELECT id,lat,lat,lon,lon FROM assets WHERE lat IS NOT NULL;`))
	drain(t, g, "places")
	h := g.routes(nil)
	get := func(path string) row {
		t.Helper()
		var result row
		must(t, json.Unmarshal([]byte(request(t, h, path)), &result))
		return result
	}
	list := func(path string, n int) []row {
		t.Helper()
		var items []row
		must(t, json.Unmarshal([]byte(request(t, h, path)), &items))
		if len(items) != n {
			t.Fatalf("%s: expected %d, got %v", path, n, items)
		}
		return items
	}
	for path, place := range map[string]string{
		"photos/1": "", "photos/2": "Práha, CZ", "photos/3": "Vienna, AT", "photos/4": "Vienna, AT", "photos/5": "Vienna, AT", "photos/6": "Práha, CZ", "photos/7": "",
		"places/day?date=2020-03-01": "", "places/day?date=2020-03-02": "Vienna, AT", "places/day?date=2020-03-20": "Vienna, AT", "places/day?date=2020-04-04": "Práha, CZ",
	} {
		got := get(path)
		if got.str("place") != place {
			t.Fatalf("%s expected %q, got %v", path, place, got)
		}
	}
	if p := get("photos/3"); p["lat"] != nil || p.str("place_source") != "inferred" || p["place_lat"] != 48.0 {
		t.Fatal(p)
	}
	if p := get("photos/2"); p["lat"] != 50.02 || p.str("place_source") != "gps" {
		t.Fatal(p)
	}
	list("photos?q=praha", 3)
	list("photos?q=Bohemia", 3)
	list("photos?place="+url.QueryEscape("Vienna, AT"), 3)
	list("photos?country=at&gps=0", 2)
	list("photos?bbox=15.99,47.99,16.001,48.001", 2)
	if p := list("map?bbox=15.99,47.99,16.001,48.001", 1)[0]; p["inferred"] != 2.0 {
		t.Fatal(p)
	}
	if p := list("timeline?year=2020&sort=oldest", 2)[0]; p["places"].([]any)[0] != "Vienna, AT" {
		t.Fatal(p)
	}
	if p := list("timeline?q=praha&year=2020", 2)[1]; len(p["places"].([]any)) != 1 {
		t.Fatal(p)
	}
	must(t, g.write.exec("UPDATE files SET active=0 WHERE asset=4"))
	drain(t, g, "places")
	if p := get("photos/5"); p.str("place") != "Práha, CZ" {
		t.Fatal(p)
	}
	list("photos?q=Vienna", 0)
	must(t, g.write.exec("UPDATE assets SET lat=NULL,lon=NULL"))
	drain(t, g, "places")
	list("photos?q=praha", 0)
}

func TestInlineOriginal(t *testing.T) {
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	must(t, g.Scan())
	for _, inline := range []bool{false, true} {
		path := prefix + "photos/1/original"
		if inline {
			path += "?inline=1"
		}
		w := httptest.NewRecorder()
		g.routes(nil).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || (w.Header().Get("Content-Disposition") == "inline") != inline {
			t.Fatal(w.Code, w.Header())
		}
	}
}

func TestRiverPlaces(t *testing.T) {
	cfg := fixture(t)
	cfg.Cities = filepath.Join(t.TempDir(), "cities.csv")
	cfg.IgnoreCountries = "AA"
	must(t, os.WriteFile(cfg.Cities, []byte("lat,lon,name,admin1,admin2,cc\n45,12,First,West,,AA\n55,10,Second,North,,BB\n"), 0600))
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.write.c.script(`INSERT INTO assets(id,live,taken,lat,lon) VALUES
 (1,1,'2020-03-01',55,10),(2,1,'2020-03-02',45,12),(3,1,'2020-03-03',NULL,NULL)`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	must(t, g.startRiver(ctx))
	deadline := time.Now().Add(10 * time.Second)
	for {
		rows, e := g.read.query("SELECT status,error FROM jobs WHERE kind='places'")
		must(t, e)
		if len(rows) != 1 || rows[0].str("error") != "" || time.Now().After(deadline) {
			t.Fatal(rows)
		}
		if rows[0].str("status") == "done" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	day, e := g.placeDay("2020-03-03")
	must(t, e)
	if day.str("place") != "Second, BB" || day.str("place_source") != "inferred" {
		t.Fatal(day)
	}
	rows, e := g.read.query("SELECT place FROM asset_places JOIN place_names USING(location) WHERE asset=2")
	must(t, e)
	if len(rows) != 1 || rows[0].str("place") != "First, AA" {
		t.Fatal(rows)
	}
	periods, e := g.timeline(url.Values{"screenshot": {"0"}})
	must(t, e)
	if len(periods) != 1 || periods[0]["places"].([]string)[0] != "Second, BB" {
		t.Fatal(periods)
	}
}
