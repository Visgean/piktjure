package gallery

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

func readMapping(data string) (map[string]any, error) {
	m := map[string]any{}
	if e := yaml.Unmarshal([]byte(data), &m); e != nil {
		return nil, e
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func parseAlbum(files row) (row, error) {
	meta, e := readMapping(files.str("album.yaml"))
	if e != nil {
		return nil, fmt.Errorf("album.yaml: %w", e)
	}
	alt, e := readMapping(files.str("alt.yaml"))
	if e != nil {
		return nil, fmt.Errorf("alt.yaml: %w", e)
	}
	info := strings.ReplaceAll(files.str("info.md"), "\r\n", "\n")
	if strings.HasPrefix(info, "---\n") {
		front, body, found := strings.Cut(info[4:]+"\n", "\n---\n")
		if found {
			fields, e := readMapping(front)
			if e != nil {
				return nil, fmt.Errorf("info.md: %w", e)
			}
			if v, ok := fields["collect"]; ok {
				meta["collect"] = v
			}
			info = strings.TrimSpace(body)
		}
	}
	for _, key := range []string{"photo_order", "subalbum_order", "embedded_order"} {
		if value, ok := meta[key]; ok {
			if _, ok := value.([]any); !ok {
				return nil, fmt.Errorf("album.yaml: %s must be a list", key)
			}
		}
	}
	return row{"meta": meta, "alt": alt, "info": info}, nil
}

func asRow(x any) row  { r, _ := x.(map[string]any); return row(r) }
func list(x any) []any { a, _ := x.([]any); return a }
func (g *Gallery) importAlbum(p string) (update, error) {
	req := row{}
	for _, name := range []string{"album.yaml", "alt.yaml", "info.md", ".secret"} {
		path := filepath.Join(p, name)
		i, e := g.root.Lstat(path)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if !i.Mode().IsRegular() || i.Size() > 8<<20 {
			return nil, errors.New("invalid sidecar " + path)
		}
		data, e := g.root.ReadFile(path)
		if e != nil {
			return nil, e
		}
		req[name] = string(data)
	}
	a, e := parseAlbum(req)
	if e != nil {
		return nil, e
	}
	m := asRow(a["meta"])
	meta, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	alt := asRow(a["alt"])
	photos := asRow(m["photos"])
	positions := map[string]int{}
	for i, x := range list(m["photo_order"]) {
		positions[fmt.Sprint(x)] = i + 1
	}
	return func(c conn) error {
		if e := c.exec("UPDATE albums SET info=?,meta=?,secret=? WHERE path=?", a["info"], string(meta), flag(req[".secret"] != nil || m["secret"] == true), p); e != nil {
			return e
		}
		files, e := c.query("SELECT path FROM files WHERE folder=? AND active=1", p)
		if e != nil {
			return e
		}
		for _, f := range files {
			name := filepath.Base(f.str("path"))
			if e = c.exec("UPDATE files SET description=?1,alt=?2,pos=?3 WHERE path=?4 AND (description<>?1 OR alt<>?2 OR coalesce(pos,0)<>?3)", asRow(photos[name]).str("description"), alt.str(name), positions[name], f["path"]); e != nil {
				return e
			}
		}
		return nil
	}, nil
}
