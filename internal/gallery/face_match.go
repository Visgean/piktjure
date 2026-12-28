package gallery

import (
	"encoding/json"
	"math"
	"sync"
)

// Timeline, grid pages and viewer navigation share a single search.
// Retain only the most recent asset IDs, never the recognition vectors.
type faceMatchCache struct {
	sync.Mutex
	id, version int64
	assets      string
}

func (g *Gallery) matchingAssets(id int64) (string, error) {
	cache := &g.faceMatches
	cache.Lock()
	defer cache.Unlock()
	seed, err := g.read.query(`SELECT f.asset,f.box,f.embedding,f.model,r.version
 FROM faces f JOIN face_revision r ON r.id=1 WHERE f.id=?
 AND EXISTS(SELECT 1 FROM files WHERE asset=f.asset AND active=1)`, id)
	if err != nil || len(seed) == 0 {
		return "[]", err
	}
	face := seed[0]
	if cache.id == id && cache.version == face.num("version") {
		return cache.assets, nil
	}
	asset := face.num("asset")
	ids := []int64{asset}
	var v []float64
	model := face.str("model")
	if json.Unmarshal([]byte(face.str("embedding")), &v) != nil || len(v) == 0 {
		// Apple imports carry boxes only. Use a local detection only when a
		// single face clearly overlaps the selected box in the same photo.
		local, err := g.read.query("SELECT box,embedding,model FROM faces WHERE asset=? AND id<>? AND embedding<>'[]'", asset, id)
		if err != nil {
			return "", err
		}
		v = nil
		for _, candidate := range local {
			if !sameRegion(face.str("box"), candidate.str("box")) {
				continue
			}
			var other []float64
			if json.Unmarshal([]byte(candidate.str("embedding")), &other) != nil || len(other) == 0 {
				continue
			}
			if len(v) > 0 {
				v = nil
				break
			}
			v, model = other, candidate.str("model")
		}
	}
	if len(v) > 0 && model != "" {
		rows, err := g.read.pool.Query("SELECT asset,embedding FROM faces WHERE model=? AND asset<>? AND embedding<>'[]'", model, asset)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		seen := map[int64]bool{}
		var other []float64
		for rows.Next() {
			var candidate int64
			var raw []byte
			if err := rows.Scan(&candidate, &raw); err != nil {
				return "", err
			}
			if seen[candidate] || json.Unmarshal(raw, &other) != nil {
				continue
			}
			if cosine(v, other) > faceThreshold {
				seen[candidate] = true
				ids = append(ids, candidate)
			}
		}
		if err := rows.Err(); err != nil {
			return "", err
		}
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return "", err
	}
	cache.id, cache.version, cache.assets = id, face.num("version"), string(encoded)
	return cache.assets, nil
}

func sameRegion(first, second string) bool {
	var a, b []float64
	if json.Unmarshal([]byte(first), &a) != nil || json.Unmarshal([]byte(second), &b) != nil || len(a) != 4 || len(b) != 4 {
		return false
	}
	if a[2] <= 0 || a[3] <= 0 || b[2] <= 0 || b[3] <= 0 {
		return false
	}
	width := math.Min(a[0]+a[2], b[0]+b[2]) - math.Max(a[0], b[0])
	height := math.Min(a[1]+a[3], b[1]+b[3]) - math.Max(a[1], b[1])
	intersection := width * height
	return width > 0 && height > 0 && intersection/(a[2]*a[3]+b[2]*b[3]-intersection) >= 0.5
}
