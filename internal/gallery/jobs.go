package gallery

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

type update func(conn) error

// Assets offline during the initial backfill can return after a move or
// through hash deduplication. Never reset a pending or cancelled job.
func queueReactivatedPreview(c conn, id any) error {
	return c.exec(`INSERT OR IGNORE INTO jobs(kind,target)
 SELECT 'preview',id FROM assets WHERE id=? AND preview=0`, id)
}
func (g *Gallery) cache(id, k string) string { return filepath.Join(g.Cache, id+"-"+k+".jpg") }
func (g *Gallery) process(ctx context.Context, k, id string) (update, error) {
	if k == "places" {
		return g.indexPlaces(ctx)
	}
	if k == "tiny" {
		return nil, g.backfillTiny(ctx, id)
	}
	if k == "album" {
		return g.importAlbum(id)
	}
	rows, e := g.read.query("SELECT path,stamp,width,height,screenshot_exif FROM files JOIN assets a ON a.id=files.asset WHERE asset=? AND active=1 LIMIT 1", id)
	if e != nil || len(rows) == 0 {
		return nil, e
	}
	f := rows[0]
	p := f.str("path")
	i, e := g.root.Stat(p)
	if e != nil {
		return nil, e
	}
	if stamp(i) != f.str("stamp") {
		g.Trigger()
		return nil, errors.New("source changed")
	}
	var save update
	switch k {
	case "category":
		cat := "square"
		if f.num("width") > f.num("height") {
			cat = "landscape"
		} else if f.num("height") > f.num("width") {
			cat = "portrait"
		}
		save = func(c conn) error { return c.exec("UPDATE assets SET category=? WHERE id=?", cat, id) }
	case "hash":
		file, e := g.root.Open(p)
		if e != nil {
			return nil, e
		}
		defer file.Close()
		h := sha256.New()
		if _, e = io.Copy(h, file); e != nil {
			return nil, e
		}
		hash := fmt.Sprintf("%x", h.Sum(nil))
		save = func(c conn) error {
			matches, e := c.query("SELECT id,exif FROM assets WHERE hash=? AND id<>?", hash, id)
			if e != nil {
				return e
			}
			if len(matches) == 0 {
				if g.Models != "" && !isVideo(p) {
					if e = c.exec("INSERT OR IGNORE INTO jobs(kind,target,model) VALUES('analysis',?,?)", id, g.modelVersion); e != nil {
						return e
					}
				}
				return c.exec("UPDATE assets SET hash=? WHERE id=?", hash, id)
			}
			canonical := matches[0]["id"]
			if e = c.exec("INSERT OR IGNORE INTO notes SELECT ?,source,text FROM notes WHERE asset=?", canonical, id); e != nil {
				return e
			}
			if e = c.exec("UPDATE files SET asset=? WHERE asset=?", canonical, id); e != nil {
				return e
			}
			if e = c.exec("DELETE FROM notes WHERE asset=?", id); e != nil {
				return e
			}
			if e = c.exec("DELETE FROM jobs WHERE target=? AND kind NOT IN ('hash','album')", id); e != nil {
				return e
			}
			if e = queueReactivatedPreview(c, canonical); e != nil {
				return e
			}
			if e = refreshNames(c, canonical); e != nil {
				return e
			}
			if matches[0]["exif"] == nil {
				if e = enqueue(c, "metadata", canonical, 1); e != nil {
					return e
				}
			}
			if e = c.exec("DELETE FROM geo WHERE id=?", id); e != nil {
				return e
			}
			return c.exec("DELETE FROM assets WHERE id=?", id)
		}
	case "metadata", "thumb", "preview", "analysis", "transcode", "rendition":
		file, e := g.root.Open(p)
		if e != nil {
			return nil, e
		}
		defer file.Close()
		if k == "transcode" || k == "rendition" {
			if k == "transcode" {
				if !isVideo(p) {
					return nil, errors.New("not a movie")
				}
				e = g.encodeMovie(ctx, file, g.variant(id, 1920, true), 1920)
			} else {
				e = g.prepareViews(ctx, id, file, int(f.num("width")), int(f.num("height")), isVideo(p))
			}
			if e != nil {
				return nil, e
			}
			save = func(conn) error { return nil }
			break
		}
		var media *media
		if isVideo(p) {
			if k == "analysis" {
				return nil, nil
			}
			if k == "metadata" {
				media, e = probeMovie(ctx, file)
			} else {
				media, e = g.poster(ctx, file, posterSize(k))
			}
		} else {
			media, e = openMedia(file, k != "metadata")
		}
		if e != nil {
			return nil, e
		}
		if k != "metadata" {
			limit := 480
			if k == "preview" {
				limit = 2048
			} else if k == "analysis" {
				limit = 1600
			}
			if g.GPU && !g.activity.idle.Load() && k != "analysis" {
				media.gpu = &g.gpu
			}
			img, e := media.render(ctx, limit)
			if e != nil {
				return nil, e
			}
			if k == "analysis" {
				result, e := g.analyzePhoto(ctx, img)
				if e != nil {
					return nil, e
				}
				result["model"] = g.modelVersion
				result["id"] = id
				save = func(c conn) error { return storeAnalysis(c, result) }
			} else {
				if e = g.writeJPEG(img, id, k); e != nil {
					return nil, e
				}
				if k == "thumb" {
					if e = g.saveTiny(ctx, id, img); e != nil {
						return nil, e
					}
				}
				save = func(c conn) error { return c.exec("UPDATE assets SET "+k+"=1 WHERE id=?", id) }
			}
		} else {
			a, e := metadata(media.raw, media.w, media.h)
			if e != nil {
				return nil, e
			}
			a["screenshot_exif"] = flag(screenshotComment(media.raw.str("UserComment")))
			save = func(c conn) error {
				if isVideo(p) {
					if e := c.exec("UPDATE videos SET duration=?,codec=?,audio=? WHERE asset=?", media.raw["Duration"], media.raw["Codec"], media.raw["Audio"], id); e != nil {
						return e
					}
				}
				keys := strings.Fields("taken source camera make lens iso focal aperture shutter width height lat lon exif screenshot_exif")
				args := []any{}
				for _, key := range keys {
					args = append(args, a[key])
				}
				if e := c.exec("UPDATE assets SET "+strings.Join(keys, "=?,")+"=? WHERE id=?", append(args, id)...); e != nil {
					return e
				}
				if a["taken"] == nil || a["screenshot_exif"] == 1 || f.num("screenshot_exif") == 1 {
					if e := refreshNames(c, id); e != nil {
						return e
					}
				}
				if e := c.exec("DELETE FROM geo WHERE id=?", id); e != nil {
					return e
				}
				if a["lat"] != nil && a["lon"] != nil {
					if e := c.exec("INSERT INTO geo VALUES(?,?,?,?,?)", id, a["lat"], a["lat"], a["lon"], a["lon"]); e != nil {
						return e
					}
				}
				return enqueue(c, "category", id, 0)
			}
		}
	default:
		return nil, errors.New("unknown job")
	}
	i, e = g.root.Stat(p)
	if e != nil || stamp(i) != f.str("stamp") {
		g.Trigger()
		return nil, errors.New("source changed during processing")
	}
	return func(c conn) error {
		v, e := c.query("SELECT 1 FROM files WHERE asset=? AND active=1 LIMIT 1", id)
		if e != nil || len(v) == 0 {
			return e
		}
		return save(c)
	}, nil
}
