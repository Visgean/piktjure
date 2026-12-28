package gallery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMacClient(t *testing.T) {
	g, err := Open(fixture(t))
	must(t, err)
	defer g.Close()
	must(t, g.Scan())
	drain(t, g, "hash", "thumb", "preview")
	h := g.Handler(nil)
	var cookie *http.Cookie
	call := func(method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost"+prefix+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d: %s", path, w.Code, w.Body.String())
		}
		if cs := w.Result().Cookies(); len(cs) > 0 {
			cookie = cs[0]
		}
		return w.Body.String()
	}
	for _, p := range []string{"photos/match", "apple/photos", "photos/cached-thumbs"} {
		call("POST", p, "{}", 401)
	}
	for _, path := range []string{"photos/1/cached-thumb", "photos/thumb-manifest", "photos?grid=cached"} {
		call("GET", path, "", 401)
	}
	var pair row
	first := call("POST", "session/pair", "", 202)
	must(t, json.Unmarshal([]byte(first), &pair))
	if cookie == nil || cookie.MaxAge != requestSeconds || call("POST", "session/pair", "", 202) != first {
		t.Fatal("unstable request")
	}
	pending := cookie
	must(t, g.Approve(pair.str("code")))
	call("POST", "session/pair", "", 204)
	active := cookie
	if active.Value == pending.Value || active.MaxAge != sessionSeconds {
		t.Fatal("missing approval exchange")
	}
	cookie = pending
	call("GET", "session", "", 401)
	cookie = active
	call("GET", "session", "", 204)
	var photos []row
	must(t, json.Unmarshal([]byte(call("GET", "photos", "", 200)), &photos))
	hash := photos[0].str("hash")
	if len(hash) != 64 {
		t.Fatal("expected SHA-256")
	}
	missing := strings.Repeat("0", 64)
	var matches []row
	must(t, json.Unmarshal([]byte(call("POST", "photos/match", fmt.Sprintf(`{"hashes":[%q,%q,%q]}`, missing, strings.ToUpper(hash), hash), 200)), &matches))
	if len(matches) != 3 || matches[0]["id"] != nil || matches[1].str("path") != "public/a.jpg" || matches[2].str("id") != "1" {
		t.Fatal(matches)
	}
	for _, kind := range []string{"thumb", "preview"} {
		if !strings.HasPrefix(call("GET", "photos/1/"+kind, "", 200), "\xff\xd8") {
			t.Fatal(kind)
		}
	}
	call("POST", "annotations", `{"id":1,"text":"manual note"}`, 200)
	batch := fmt.Sprintf(`{"items":[{"hash":%q,"caption":"Unmatched"},{"hash":%q,"caption":"Prague","favorite":true,"title":"Trip","faces":[{"name":"Sam","box":[0.1,0.2,0.3,0.4]}]}]}`, missing, hash)
	dry := strings.Replace(batch, "{", `{"dryRun":true,`, 1)
	for _, body := range []string{dry, batch, batch} {
		var out map[string]int
		must(t, json.Unmarshal([]byte(call("POST", "apple/photos", body, 200)), &out))
		if out["matched"] != 1 || out["unmatched"] != 1 || out["faces"] != 1 {
			t.Fatal(out)
		}
		if body == dry {
			detail := call("GET", "photos/1", "", 200)
			if strings.Contains(detail, "Prague") || strings.Contains(detail, "apple_photos") || strings.Contains(detail, "Sam") {
				t.Fatal("dry run wrote data")
			}
		}
	}
	if !strings.Contains(call("GET", "photos?person=Sam&q=Prague", "", 200), hash) {
		t.Fatal("not searchable")
	}
	faces, err := g.read.query("SELECT * FROM faces")
	must(t, err)
	if len(faces) != 1 || faces[0].str("model") != appleSource {
		t.Fatal(faces)
	}
	call("POST", "faces/name", fmt.Sprintf(`{"id":%d,"name":"Alex"}`, faces[0].num("id")), 200)
	call("POST", "apple/photos", batch, 200)
	detail := call("GET", "photos/1", "", 200)
	for _, want := range []string{"manual note", "Prague", "Alex", `"favorite":true`, appleSource} {
		if !strings.Contains(detail, want) {
			t.Fatal(want, detail)
		}
	}
	for _, box := range []string{"[0,0,1,2]", "[0,0,0,1]", "[null,0,1,1]", "[0.9,0,0.5,1]", "[]"} {
		call("POST", "apple/photos", strings.Replace(batch, "[0.1,0.2,0.3,0.4]", box, 1), 400)
	}
	must(t, g.write.exec("UPDATE files SET active=0"))
	absent := call("POST", "photos/match", fmt.Sprintf(`{"hashes":[%q]}`, hash), 200)
	if !strings.Contains(absent, `"id":null`) {
		t.Fatal(absent)
	}
	must(t, ManageAccess(g.Data, "", true))
	call("POST", "apple/photos", batch, 401)
}
