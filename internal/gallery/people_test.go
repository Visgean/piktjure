package gallery

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPeopleReview(t *testing.T) {
	cfg := fixture(t)
	g, err := Open(cfg)
	must(t, err)
	defer func() {
		if g != nil {
			g.Close()
		}
	}()
	must(t, g.Scan())
	drain(t, g, "hash")
	must(t, g.write.exec(`INSERT INTO faces(id,asset,box,name,embedding,model) VALUES
 (11,1,'[0,0,0.2,0.3]','','[]','apple-photos'),
 (12,1,'[0.4,0,0.2,0.3]','','[1,0]','local'),
 (13,1,'[0.2,0,0.2,0.3]','Sam','[]','apple-photos'),
 (14,1,'[0.5,0,0.2,0.3]','','[]','apple-photos'),
 (15,2,'[0.6,0,0.2,0.3]','','[]','apple-photos');`))
	h := g.routes(nil)
	check := func(method, path, body string, status int) {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost"+prefix+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		if status == 401 {
			g.Handler(nil).ServeHTTP(w, r)
		} else {
			h.ServeHTTP(w, r)
		}
		if w.Code != status {
			t.Fatalf("%s got %d expected %d: %s", path, w.Code, status, w.Body.String())
		}
	}
	check("GET", "faces/unassigned", "", 401)
	check("POST", "faces/assign", "{}", 401)
	check("POST", "people/visibility", "{}", 401)
	check("GET", "people?hidden=1", "", 401)
	check("GET", "faces/unassigned?after=-1", "", 400)
	for _, body := range []string{`{"ids":[],"name":"Ada"}`, `{"ids":[11,11],"name":"Ada"}`, `{"ids":[11],"name":" "}`, `{"ids":[0],"name":"Ada"}`} {
		check("POST", "faces/assign", body, 400)
	}
	check("POST", "people/visibility", `{"name":"Sam"}`, 400)
	check("POST", "people/visibility", `{"name":"","hidden":true}`, 400)
	check("POST", "faces/assign", `{"ids":[11,13],"name":"Wrong"}`, 409)
	check("POST", "faces/assign", `{"ids":[11,15],"name":"Wrong"}`, 409)
	var page []row
	first := request(t, h, "faces/unassigned?limit=2")
	must(t, json.Unmarshal([]byte(first), &page))
	if len(page) != 2 || page[0].str("id") != "11" || page[1].str("id") != "12" || strings.Contains(first, "embedding") {
		t.Fatal(first)
	}
	must(t, json.Unmarshal([]byte(request(t, h, "faces/unassigned?after=12")), &page))
	if len(page) != 1 || page[0].str("id") != "14" {
		t.Fatal(page)
	}
	request(t, h, "faces/assign", `{"ids":[11,12],"name":" Ada "}`)
	request(t, h, "faces/assign", `{"ids":[14],"name":"Sam"}`)
	if strings.TrimSpace(request(t, h, "faces/unassigned")) != "[]" {
		t.Fatal("unassigned faces remain")
	}
	checks, err := g.read.query("SELECT count(*) n FROM faces WHERE confirmed=1 AND name='Ada'")
	must(t, err)
	if checks[0].num("n") != 2 {
		t.Fatal(checks)
	}
	request(t, h, "people/visibility", `{"name":"Ada","hidden":true}`)
	g.Close()
	g, err = Open(cfg)
	must(t, err)
	h = g.routes(nil)
	visible := request(t, h, "people")
	hidden := request(t, h, "people?hidden=1")
	if strings.Contains(visible, "Ada") || !strings.Contains(visible, "Sam") || !strings.Contains(hidden, "Ada") || strings.Contains(hidden, "Sam") {
		t.Fatal(visible, hidden)
	}
	if !strings.Contains(request(t, h, "photos?person=Ada"), "a.jpg") {
		t.Fatal("hiding removed photos")
	}
	request(t, h, "people/visibility", `{"name":"Ada","hidden":false}`)
	if !strings.Contains(request(t, h, "people"), "Ada") {
		t.Fatal("restore failed")
	}
}

func TestFindThisPerson(t *testing.T) {
	g, err := Open(fixture(t))
	must(t, err)
	defer g.Close()
	must(t, g.write.exec(`
 INSERT INTO assets(id,live,taken) VALUES(1,1,'2026-03-01'),(2,1,'2026-03-02'),(3,1,NULL),(4,1,NULL),(5,0,NULL);
 INSERT INTO files(asset,path,folder,active) VALUES(1,'one.jpg','',1),(2,'two.jpg','',1),(3,'three.jpg','',1),(4,'four.jpg','',1),(5,'missing.jpg','',0);
 INSERT INTO faces(id,asset,box,embedding,model) VALUES
 (11,1,'[0,0,0.2,0.2]','[1,0]','local'),
 (12,1,'[0.6,0,0.2,0.2]','[0,1]','local'),
 (13,1,'[0.01,0,0.2,0.2]','[]','apple-photos'),
 (14,1,'[0,0.7,0.1,0.2]','[]','apple-photos'),
 (21,2,'[0,0,0.2,0.2]','[0.9,0.1]','local'),
 (31,3,'[0,0,0.2,0.2]','[0,1]','local'),
 (41,4,'[0,0,0.2,0.2]','[1,0]','different'),
 (51,5,'[0,0,0.2,0.2]','[1,0]','local');`))
	h := g.routes(nil)
	check := func(query string, want ...int) {
		t.Helper()
		var result []struct{ ID int }
		must(t, json.Unmarshal([]byte(request(t, h, "photos?face="+query)), &result))
		if len(result) != len(want) {
			t.Fatalf("%s got %v want %v", query, result, want)
		}
		for i, id := range want {
			if result[i].ID != id {
				t.Fatal(query, result)
			}
		}
	}
	check("11", 2, 1)
	check("11&around=2", 2, 1)
	check("11&sort=oldest", 1, 2)
	check("12", 1, 3)
	check("13", 2, 1)
	check("14", 1)
	check("51")
	check("999")
	if got := request(t, h, "timeline?face=11"); !strings.Contains(got, `"n":2`) {
		t.Fatal(got)
	}
	check("11&grid=cached&compact=1", 2, 1)
	must(t, g.write.exec("UPDATE faces SET embedding='[0,1]' WHERE id=21"))
	check("11", 1)
	must(t, g.write.exec("INSERT INTO faces(id,asset,box,embedding,model) VALUES(22,2,'[0,0,0.1,0.1]','[1,0]','local')"))
	check("11", 2, 1)
	must(t, g.write.exec("DELETE FROM faces WHERE id=22"))
	check("11", 1)
	must(t, g.write.exec("UPDATE faces SET box='[0.02,0,0.2,0.2]' WHERE id=12"))
	check("13", 1)
	rows, err := g.read.query("SELECT id FROM faces WHERE name<>'' OR confirmed<>0")
	must(t, err)
	if len(rows) > 0 {
		t.Fatal("search changed identities")
	}
}
