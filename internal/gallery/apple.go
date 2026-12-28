package gallery

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const appleSource = "apple-photos"

type appleFace struct {
	Name string     `json:"name"`
	Box  []*float64 `json:"box"`
}
type applePhoto struct {
	Hash     string      `json:"hash"`
	Title    *string     `json:"title"`
	Favorite *bool       `json:"favorite"`
	Caption  string      `json:"caption"`
	Faces    []appleFace `json:"faces"`
}

func normalizeHash(s string) (string, error) {
	if len(s) != 64 {
		return "", errors.New("expected a SHA-256 hex digest")
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", errors.New("invalid hash")
	}
	return strings.ToLower(s), nil
}

func decodeNative(body io.Reader, dst any) error {
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON object")
	}
	return nil
}

// Match by bytes, never by a basename or by the client-supplied path.
func (g *Gallery) nativeImport(path string, body io.Reader) (any, error) {
	if path == "photos/match" {
		var req struct {
			Hashes []string `json:"hashes"`
		}
		if err := decodeNative(body, &req); err != nil {
			return nil, err
		}
		if len(req.Hashes) < 1 || len(req.Hashes) > 500 {
			return nil, errors.New("expected 1 to 500 hashes")
		}
		for i, h := range req.Hashes {
			normalized, err := normalizeHash(h)
			if err != nil {
				return nil, err
			}
			req.Hashes[i] = normalized
		}
		hashes, _ := json.Marshal(req.Hashes)
		return g.read.query(`SELECT j.value AS hash,a.id,
 (SELECT path FROM files WHERE asset=a.id AND active=1 ORDER BY path LIMIT 1) AS path
 FROM json_each(?) j LEFT JOIN assets a ON a.hash=j.value
 AND EXISTS(SELECT 1 FROM files WHERE asset=a.id AND active=1)
 ORDER BY j.key`, string(hashes))
	}
	var req struct {
		Items  []applePhoto `json:"items"`
		DryRun bool         `json:"dryRun"`
	}
	if err := decodeNative(body, &req); err != nil {
		return nil, err
	}
	if len(req.Items) < 1 || len(req.Items) > 50 {
		return nil, errors.New("expected 1 to 50 items")
	}
	for i := range req.Items {
		if err := req.Items[i].validate(); err != nil {
			return nil, err
		}
	}
	matched, faces := 0, 0
	err := g.write.tx(func(c conn) error {
		for _, p := range req.Items {
			rows, err := c.query(`SELECT id FROM assets WHERE hash=? AND EXISTS
 (SELECT 1 FROM files WHERE asset=assets.id AND active=1)`, p.Hash)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				continue
			}
			id := rows[0].num("id")
			matched++
			faces += len(p.Faces)
			if req.DryRun {
				continue
			}
			metadata := row{}
			if p.Title != nil {
				metadata["title"] = *p.Title
			}
			if p.Favorite != nil {
				metadata["favorite"] = *p.Favorite
			}
			if len(metadata) > 0 {
				data, err := json.Marshal(metadata)
				if err != nil {
					return err
				}
				if err = c.exec(`INSERT INTO apple_metadata(asset,metadata) VALUES(?,?)
 ON CONFLICT(asset) DO UPDATE SET metadata=json_patch(apple_metadata.metadata,excluded.metadata)`, id, string(data)); err != nil {
					return err
				}
			}
			if p.Caption != "" {
				if err = c.exec(`INSERT INTO notes(asset,source,text) VALUES(?,?,?)
 ON CONFLICT(asset,source) DO UPDATE SET text=excluded.text`, id, appleSource, p.Caption); err != nil {
					return err
				}
				if err = c.exec("UPDATE files SET asset=asset WHERE asset=?", id); err != nil {
					return err
				}
			}
			// No synthetic embeddings. A confirmed local correction always wins.
			for _, face := range p.Faces {
				box, _ := json.Marshal(face.Box)
				if err = c.exec(`INSERT INTO faces(asset,box,name,embedding,model) VALUES(?,?,?,'[]',?)
 ON CONFLICT(asset,box,model) DO UPDATE SET name=excluded.name
 WHERE confirmed=0 AND excluded.name<>''`, id, string(box), face.Name, appleSource); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return row{"matched": matched, "unmatched": len(req.Items) - matched, "faces": faces}, err
}

func (p *applePhoto) validate() error {
	h, err := normalizeHash(p.Hash)
	if err != nil {
		return err
	}
	p.Hash = h
	p.Caption = strings.TrimSpace(p.Caption)
	if len(p.Caption) > 16384 || len(p.Faces) > 100 || (p.Title != nil && len(*p.Title) > 4096) {
		return errors.New("expected a title up to 4 KiB, a caption up to 16 KiB and at most 100 faces")
	}
	for i := range p.Faces {
		f := &p.Faces[i]
		f.Name = strings.TrimSpace(f.Name)
		if len(f.Name) > 256 || len(f.Box) != 4 {
			return errors.New("invalid face name or box")
		}
		for _, n := range f.Box {
			if n == nil || *n < 0 || *n > 1 {
				return errors.New("invalid face coordinate")
			}
		}
		b := f.Box
		if *b[2] <= 0 || *b[3] <= 0 || *b[0]+*b[2] > 1 || *b[1]+*b[3] > 1 {
			return errors.New("face box outside photo")
		}
	}
	return nil
}
