package gallery

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
)

func vector(x any) []float64 {
	var v []float64
	b, _ := json.Marshal(x)
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	return v
}

const faceThreshold = 0.55

func cosine(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return -1
	}
	var dot, x, y float64
	for i, v := range a {
		dot += v * b[i]
		x += v * v
		y += b[i] * b[i]
	}
	if x*y <= 0 {
		return -1
	}
	return dot / math.Sqrt(x*y)
}
func (g *Gallery) analysis(a row) (row, error) {
	model := a.str("model")
	if model == "" {
		return nil, errors.New("model required")
	}
	return row{}, g.write.tx(func(c conn) error { return storeAnalysis(c, a) })
}
func storeAnalysis(c conn, a row) error {
	model := a.str("model")
	if labels := a.str("labels"); labels != "" {
		if e := c.exec("INSERT OR REPLACE INTO notes VALUES(?,?,?)", a["id"], "categories:"+model, labels); e != nil {
			return e
		}
		if e := c.exec("UPDATE files SET asset=asset WHERE asset=?", a["id"]); e != nil {
			return e
		}
	}
	ids, e := c.query("SELECT id FROM assets WHERE id=? AND hash IS NOT NULL", a["id"])
	if e != nil {
		return e
	}
	if len(ids) == 0 {
		return errors.New("wait for a stable asset")
	}
	if v := vector(a["embedding"]); len(v) > 0 {
		b, _ := json.Marshal(v)
		if e = c.exec("INSERT OR REPLACE INTO vectors VALUES(?,?,?)", a["id"], model, string(b)); e != nil {
			return e
		}
	}
	for _, x := range list(a["faces"]) {
		face := asRow(x)
		box := vector(face["box"])
		v := vector(face["embedding"])
		if len(box) != 4 || len(v) == 0 {
			return errors.New("expected face box and vector")
		}
		b, _ := json.Marshal(box)
		emb, _ := json.Marshal(v)
		// Only manually named examples teach the matcher.
		known, e := c.query("SELECT embedding,name FROM faces WHERE model=? AND name<>'' AND confirmed=1", model)
		if e != nil {
			return e
		}
		name := ""
		best := faceThreshold
		for _, f := range known {
			var w []float64
			_ = json.Unmarshal([]byte(f.str("embedding")), &w)
			if score := cosine(v, w); score > best {
				best = score
				name = f.str("name")
			}
		}
		if e = c.exec("INSERT INTO faces(asset,box,embedding,name,model) VALUES(?,?,?,?,?) ON CONFLICT(asset,box,model) DO UPDATE SET embedding=excluded.embedding,name=excluded.name WHERE confirmed=0", a["id"], string(b), string(emb), name, model); e != nil {
			return e
		}
	}
	return nil
}
func (g *Gallery) similar(id string) ([]row, error) {
	rows, e := g.read.query("SELECT asset,embedding FROM vectors WHERE model=(SELECT model FROM vectors WHERE asset=? LIMIT 1) AND asset IN(SELECT asset FROM files WHERE active=1)", id)
	if e != nil {
		return nil, e
	}
	var v []float64
	for _, r := range rows {
		if r.str("asset") == id {
			_ = json.Unmarshal([]byte(r.str("embedding")), &v)
		}
	}
	out := []row{}
	for _, r := range rows {
		if r.str("asset") == id {
			continue
		}
		var w []float64
		_ = json.Unmarshal([]byte(r.str("embedding")), &w)
		out = append(out, row{"id": r["asset"], "score": cosine(v, w)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["score"].(float64) > out[j]["score"].(float64) })
	return out[:min(50, len(out))], nil
}

// Naming one face also suggests the name on previously indexed matches.
// Confirmed assignments always win over future inference.
func (g *Gallery) nameFace(a row) error {
	name := a.str("name")
	return g.write.tx(func(c conn) error {
		rows, e := c.query("UPDATE faces SET name=?,confirmed=1 WHERE id=? RETURNING model,embedding", name, a["id"])
		if e != nil || len(rows) == 0 || name == "" {
			return e
		}
		var seed []float64
		if e = json.Unmarshal([]byte(rows[0].str("embedding")), &seed); e != nil {
			return e
		}
		var last int64
		for {
			batch, e := c.query("SELECT id,embedding FROM faces WHERE model=? AND id>? AND confirmed=0 AND name='' ORDER BY id LIMIT 256", rows[0]["model"], last)
			if e != nil || len(batch) == 0 {
				return e
			}
			for _, candidate := range batch {
				last = candidate.num("id")
				var other []float64
				if e = json.Unmarshal([]byte(candidate.str("embedding")), &other); e != nil {
					return e
				}
				if cosine(seed, other) > faceThreshold {
					if e = c.exec("UPDATE faces SET name=? WHERE id=?", name, last); e != nil {
						return e
					}
				}
			}
		}
	})
}
