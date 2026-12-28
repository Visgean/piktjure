package gallery

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func (g *Gallery) people(hidden string) ([]row, error) {
	const groups = `SELECT f.name,count(distinct f.asset) n,min(f.asset) id FROM faces f
 WHERE EXISTS(SELECT 1 FROM files WHERE asset=f.asset AND active=1) GROUP BY f.name`
	switch hidden {
	case "", "0":
		return g.read.query("SELECT * FROM (" + groups + ") p WHERE NOT EXISTS(SELECT 1 FROM hidden_people h WHERE h.name=p.name) ORDER BY n DESC,name")
	case "1":
		// Retain a way to restore a name even if its last photo went offline.
		return g.read.query("SELECT h.name,coalesce(p.n,0) n,p.id FROM hidden_people h LEFT JOIN (" + groups + ") p ON p.name=h.name ORDER BY h.name")
	default:
		return nil, errors.New("hidden must be 0 or 1")
	}
}

func (g *Gallery) personVisibility(a row) (row, error) {
	name, _ := a["name"].(string)
	hidden, ok := a["hidden"].(bool)
	if !ok || strings.TrimSpace(name) == "" {
		return nil, errors.New("name and boolean hidden required")
	}
	if !hidden {
		return row{}, g.write.exec("DELETE FROM hidden_people WHERE name=?", name)
	}
	return row{}, g.write.exec(`INSERT OR IGNORE INTO hidden_people(name) SELECT name FROM faces WHERE name=? LIMIT 1`, name)
}

func (g *Gallery) unassigned(q url.Values) ([]row, error) {
	var after int64
	if q.Has("after") {
		var err error
		after, err = strconv.ParseInt(q.Get("after"), 10, 64)
		if err != nil || after < 0 {
			return nil, errors.New("invalid face cursor")
		}
	}
	return g.read.query(`SELECT f.id,f.asset,f.box,f.model,a.hash,a.width,a.height,a.taken FROM faces f
 JOIN assets a ON a.id=f.asset WHERE f.name='' AND f.id>?
 AND EXISTS(SELECT 1 FROM files WHERE asset=f.asset AND active=1)
 ORDER BY f.id LIMIT ?`, after, intParam(q, "limit", 60, 1, 200))
}

// The assignment is all-or-nothing. Another client may have named a face
// after this page loaded. Never replace that correction from a stale list.
func (g *Gallery) assignFaces(w http.ResponseWriter, r *http.Request) (any, error) {
	var req struct {
		IDs  []int64 `json:"ids"`
		Name string  `json:"name"`
	}
	if err := decodeNative(http.MaxBytesReader(w, r.Body, 1<<20), &req); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || name == "__unknown" || len(name) > 256 || len(req.IDs) < 1 || len(req.IDs) > 200 {
		return nil, errors.New("provide a name and 1 to 200 face IDs")
	}
	seen := map[int64]bool{}
	for _, id := range req.IDs {
		if id < 1 || seen[id] {
			return nil, errors.New("expected distinct positive face IDs")
		}
		seen[id] = true
	}
	ids, _ := json.Marshal(req.IDs)
	conflict := errors.New("face no longer unassigned, refresh the list")
	err := g.write.tx(func(c conn) error {
		rows, err := c.query(`UPDATE faces SET name=?,confirmed=1 WHERE name='' AND id IN(SELECT value FROM json_each(?))
 AND EXISTS(SELECT 1 FROM files WHERE asset=faces.asset AND active=1) RETURNING id`, name, string(ids))
		if err != nil {
			return err
		}
		if len(rows) != len(req.IDs) {
			return conflict
		}
		return nil
	})
	if err == conflict {
		http.Error(w, err.Error(), http.StatusConflict)
		return nil, nil
	}
	return row{"assigned": len(req.IDs)}, err
}
