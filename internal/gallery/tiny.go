package gallery

import (
	"context"
	"image"
	"image/jpeg"
	"net/url"
	"os"
)

// Only old catalogues need the one-time backfill. New thumbs produce both
// resolutions from the same decoded image.
func queueTinyBackfill(c conn) error {
	rows, e := c.query("INSERT OR IGNORE INTO settings VALUES('tiny64',1) RETURNING key")
	if e != nil || len(rows) == 0 {
		return e
	}
	return c.exec("INSERT OR IGNORE INTO jobs(kind,target) SELECT 'tiny',id FROM assets WHERE live=1 AND thumb=1 ORDER BY taken DESC")
}

func (g *Gallery) saveTiny(ctx context.Context, id string, img image.Image) error {
	tiny, e := (&media{pixels: img}).render(ctx, 64)
	if e != nil {
		return e
	}
	return g.writeJPEG(tiny, id, "tiny")
}

func (g *Gallery) backfillTiny(ctx context.Context, id string) error {
	file, e := os.Open(g.cache(id, "thumb"))
	if os.IsNotExist(e) {
		// A cache miss will regenerate both sizes.
		return nil
	}
	if e != nil {
		return e
	}
	defer file.Close()
	img, e := jpeg.Decode(file)
	if e != nil {
		return e
	}
	return g.saveTiny(ctx, id, img)
}

// A virtual grid block needs only captions, IDs and a small first paint.
// JSON encodes the JPEG bytes as base64 in the same authenticated response.
func (g *Gallery) gridPage(ctx context.Context, q url.Values) ([]row, error) {
	rows, e := g.feedGrid(q, videoFields+`,a.id,taken,camera,f.path,f.stamp,f.description,f.alt,
 (SELECT state FROM review WHERE base=(SELECT value FROM settings WHERE key='root')
 AND path=f.path AND stamp=f.stamp AND state IN ('green','red')) label`)
	if e != nil {
		return nil, e
	}
	cachedOnly := q.Get("grid") == "cached"
	var missing []string
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if r.num("id") < 0 {
			continue
		}
		if jpeg, e := os.ReadFile(g.cache(r.str("id"), "tiny")); e == nil {
			r["tiny"] = jpeg
		} else if cachedOnly {
			// A dense overview may show thousands of tiles. Use only existing
			// derivatives, without scheduling a repair or opening an original.
			if thumb, err := os.ReadFile(g.cache(r.str("id"), "thumb")); err == nil {
				r["tiny"] = thumb
			}
		} else if os.IsNotExist(e) {
			if _, err := os.Stat(g.cache(r.str("id"), "thumb")); err == nil {
				missing = append(missing, r.str("id"))
			}
		}
	}
	// Promote these previews ahead of the backfill and repair evicted files.
	// Leave running, retrying and failed jobs alone.
	if len(missing) > 0 {
		e = g.write.tx(func(c conn) error {
			for _, id := range missing {
				if err := c.exec(`INSERT INTO jobs(kind,target,priority) VALUES('tiny',?,10)
                    ON CONFLICT(kind,target) DO UPDATE SET status='queued',priority=10,
                    attempts=0,error='',available=0,finished=0,version=version+1
                    WHERE river_id IS NULL AND (status='done' OR
                        (status='queued' AND priority<10 AND attempts=0))`, id); err != nil {
					return err
				}
			}
			return nil
		})
		if e == nil {
			g.notifyJobs()
		}
	}
	return rows, nil
}
