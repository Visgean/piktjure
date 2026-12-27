package gallery

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Only clean files belonging to this catalogue. Never delete missing asset records.
func (g *Gallery) maintain() error {
	entries, err := os.ReadDir(g.Cache)
	if err != nil {
		return err
	}
	alive, err := g.read.query("SELECT id FROM assets")
	if err != nil {
		return err
	}
	known := map[int64]bool{}
	for _, a := range alive {
		known[a.num("id")] = true
	}
	for _, f := range entries {
		if !f.Type().IsRegular() {
			continue
		}
		id, suffix, ok := strings.Cut(f.Name(), "-")
		if !ok || suffix != "tiny.jpg" && suffix != "thumb.jpg" && suffix != "preview.jpg" {
			continue
		}
		n, e := strconv.ParseInt(id, 10, 64)
		if e != nil || known[n] {
			continue
		}
		i, e := f.Info()
		if e != nil || time.Since(i.ModTime()) < 24*time.Hour {
			continue
		}
		if e = os.Remove(filepath.Join(g.Cache, f.Name())); e != nil {
			return e
		}
	}
	if e := g.trimVariants(); e != nil {
		return e
	}
	return g.write.exec("PRAGMA optimize")
}
