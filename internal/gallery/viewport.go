package gallery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var edges = []int{960, 1280, 1600, 1920, 2048, 2560, 3200, 3840}

func fitEdge(w, h, x, y int) int {
	if min(w, h, x, y) <= 0 {
		return 2048
	}
	need := float64(max(w, h)) * min(float64(x)/float64(w), float64(y)/float64(h))
	for _, edge := range edges {
		if float64(edge) >= need {
			return edge
		}
	}
	return edges[len(edges)-1]
}
func requestedEdge(q url.Values, r row, fallback int) int {
	if q.Has("vw") && q.Has("vh") {
		return fitEdge(int(r.num("width")), int(r.num("height")), intParam(q, "vw", 0, 1, 8192), intParam(q, "vh", 0, 1, 8192))
	}
	return intParam(q, "edge", fallback, 1, 3840)
}
func viewportBucket(value any) int {
	n, _ := value.(float64)
	if n < 1 || n > 32768 {
		return 0
	}
	return min(8192, max(64, int(math.Round(n/64))*64))
}
func topViews(c conn) ([]row, error) {
	return c.query("SELECT width,height,views FROM viewports WHERE views>=3 ORDER BY views DESC,last DESC,width DESC,height DESC LIMIT 2")
}
func profileKey(profiles []row) string {
	var key string
	for _, p := range profiles {
		key += fmt.Sprintf("%dx%d,", p.num("width"), p.num("height"))
	}
	return key
}

func (g *Gallery) recordView(a row) (row, error) {
	w, h := viewportBucket(a["width"]), viewportBucket(a["height"])
	if w == 0 || h == 0 {
		return nil, errors.New("invalid viewport")
	}
	defer g.notifyJobs()
	e := g.write.tx(func(c conn) error {
		ids, e := c.query("SELECT id FROM assets WHERE id=? AND live=1", a["id"])
		if e != nil {
			return e
		}
		if len(ids) == 0 {
			return os.ErrNotExist
		}
		id := ids[0].num("id")
		before, e := topViews(c)
		if e != nil {
			return e
		}
		if e = c.exec(`INSERT INTO viewports VALUES(?,?,1,unixepoch()) ON CONFLICT(width,height) DO UPDATE SET views=views+1,last=unixepoch()`, w, h); e != nil {
			return e
		}
		if e = c.exec("INSERT OR REPLACE INTO view_recent VALUES(?,unixepoch())", id); e != nil {
			return e
		}
		if e = c.exec("DELETE FROM view_recent WHERE asset IN (SELECT asset FROM view_recent ORDER BY last DESC LIMIT -1 OFFSET 500)"); e != nil {
			return e
		}
		after, e := topViews(c)
		if e != nil || len(after) == 0 {
			return e
		}
		if profileKey(before) != profileKey(after) {
			if e = c.exec(`INSERT INTO jobs(kind,target,priority,model)
 SELECT 'rendition',id,0,? FROM (SELECT id FROM assets WHERE live=1 ORDER BY taken DESC,id DESC LIMIT 250) WHERE true
 UNION SELECT 'rendition',asset,0,? FROM view_recent WHERE true
 ON CONFLICT(kind,target) DO UPDATE SET status='queued',model=excluded.model,attempts=0,available=0,version=version+1 WHERE jobs.status='done'`, profileKey(after), profileKey(after)); e != nil {
				return e
			}
		}
		nearby := []any{id}
		if others, ok := a["nearby"].([]any); ok {
			nearby = append(nearby, others[:min(len(others), 6)]...)
		}
		for i, item := range nearby {
			if e = c.exec(`INSERT INTO jobs(kind,target,priority,model) SELECT 'rendition',id,?,? FROM assets WHERE id=? AND live=1
 ON CONFLICT(kind,target) DO UPDATE SET priority=max(priority,excluded.priority),status='queued',model=excluded.model,attempts=0,available=0,version=version+1
 WHERE (jobs.status='done' AND (jobs.model<>excluded.model OR jobs.finished<unixepoch()-86400)) OR (jobs.status='queued' AND jobs.river_id IS NULL AND jobs.priority<excluded.priority)`, 20-i, profileKey(after), item); e != nil {
				return e
			}
		}
		return nil
	})
	return row{"ok": e == nil}, e
}
func (g *Gallery) variant(id string, edge int, video bool) string {
	ext := ".jpg"
	if video {
		ext = ".mp4"
	}
	return filepath.Join(g.Cache, "renditions", "fit-"+id+"-"+strconv.Itoa(edge)+ext)
}

// Select the smallest available version meeting the requested resolution.
// A 2048px photo preview is already part of the ordinary preview cache.
func (g *Gallery) bestVariant(id string, edge int, video bool) string {
	for _, size := range edges {
		if size < edge {
			continue
		}
		if size >= 2048 && edge <= 2048 && !video {
			break
		}
		name := g.variant(id, size, video)
		if _, e := os.Stat(name); e == nil {
			return name
		}
	}
	return ""
}
func (g *Gallery) prepareViews(ctx context.Context, id string, file *os.File, w, h int, video bool) error {
	profiles, e := topViews(g.read.c)
	if e != nil {
		return e
	}
	var img *media
	for _, v := range profiles {
		edge := fitEdge(w, h, int(v.num("width")), int(v.num("height")))
		if !video && (edge == 2048 || max(w, h) <= min(2048, edge)) {
			continue
		}
		name := g.variant(id, edge, video)
		if _, err := os.Stat(name); err == nil {
			continue
		}
		if video {
			if e = g.encodeMovie(ctx, file, name, edge); e != nil {
				return e
			}
			continue
		}
		if img == nil {
			if img, e = openMedia(file, true); e != nil {
				return e
			}
			if g.GPU {
				img.gpu = &g.gpu
			}
		}
		out, err := img.render(ctx, edge)
		if err != nil {
			return err
		}
		if e = g.jpegFile(out, name, 84); e != nil {
			return e
		}
		if g.fitsWritten.Add(1)%64 == 0 {
			if e = g.trimVariants(); e != nil {
				return e
			}
		}
	}
	return nil
}

const variantBudget int64 = 20 << 30

func (g *Gallery) trimVariants() error { return g.trimTo(variantBudget) }
func (g *Gallery) trimTo(budget int64) error {
	g.variantMu.Lock()
	defer g.variantMu.Unlock()
	dir := filepath.Join(g.Cache, "renditions")
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	var files []os.FileInfo
	var total int64
	for _, f := range entries {
		if !f.Type().IsRegular() || !strings.HasPrefix(f.Name(), "fit-") {
			continue
		}
		info, e := f.Info()
		if e != nil {
			continue
		}
		total += info.Size()
		files = append(files, info)
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, f := range files {
		if total <= budget && time.Since(f.ModTime()) < 30*24*time.Hour {
			break
		}
		if e = os.Remove(filepath.Join(dir, f.Name())); e != nil && !os.IsNotExist(e) {
			return e
		}
		total -= f.Size()
	}
	return nil
}
