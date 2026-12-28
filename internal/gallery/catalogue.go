package gallery

import (
	"context"

	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed schema.sql
var schema string

type Config struct {
	PublicOrigin                                       string
	Processing                                         string
	IdleWorkers                                        int
	IdleAfter                                          time.Duration
	GPU                                                bool
	Root, Data, Cache, Models, Cities, IgnoreCountries string
	Workers                                            int
	Interval                                           time.Duration
}
type Gallery struct {
	feed        inboxFeed
	faceMatches faceMatchCache
	snapshotMu  sync.Mutex
	variantMu   sync.Mutex
	fitsWritten atomic.Uint64
	reviewMu    sync.Mutex
	reviewSlots chan struct{}
	fullRender  chan struct{}
	activity    activity
	gpu         gpuScaler
	scheduler   scheduler
	Config
	root             *os.Root
	write, read      *db
	lock             *os.File
	scanMu           sync.Mutex
	modelVersion     string
	inference        inference
	scanning, paused atomic.Bool
	last             atomic.Value
	trigger          chan struct{}
	wg               sync.WaitGroup
}

func inside(parent, path string) bool {
	rel, e := filepath.Rel(parent, path)
	return e == nil && filepath.IsLocal(rel)
}
func Open(cfg Config) (*Gallery, error) {
	var err error
	if cfg.PublicOrigin != "" {
		cfg.PublicOrigin, err = publicOrigin(cfg.PublicOrigin)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Root, err = filepath.EvalSymlinks(cfg.Root); err != nil {
		return nil, err
	}
	if cfg.Cache == cfg.Data {
		return nil, errors.New("use separate data and cache directories")
	}
	cfg.Root, _ = filepath.Abs(cfg.Root)
	for _, p := range []*string{&cfg.Data, &cfg.Cache} {
		if *p == "" {
			return nil, errors.New("state directory required")
		}
		abs, e := filepath.Abs(*p)
		if e != nil {
			return nil, e
		}
		// Resolve the nearest existing ancestor before making directories.
		base := abs
		for {
			_, e = os.Lstat(base)
			if !os.IsNotExist(e) {
				break
			}
			base = filepath.Dir(base)
		}
		resolved, e := filepath.EvalSymlinks(base)
		if e != nil {
			return nil, e
		}
		tail, _ := filepath.Rel(base, abs)
		*p = filepath.Join(resolved, tail)
		if inside(cfg.Root, *p) || inside(filepath.Join(os.Getenv("HOME"), "Dropbox"), *p) {
			return nil, errors.New("state must be outside library and Dropbox")
		}
		if e = os.MkdirAll(*p, 0700); e != nil {
			return nil, e
		}
	}
	if cfg.Processing != "" {
		cfg.Processing, err = filepath.Abs(cfg.Processing)
		if err != nil {
			return nil, err
		}
		if inside(cfg.Root, cfg.Processing) || inside(cfg.Processing, cfg.Root) || inside(cfg.Processing, cfg.Data) || inside(cfg.Processing, cfg.Cache) {
			return nil, errors.New("processing location must be separate from library and state")
		}
	}
	g := &Gallery{fullRender: make(chan struct{}, 1), reviewSlots: make(chan struct{}, 3), Config: cfg, trigger: make(chan struct{}, 1)}
	g.gpu.idle = &g.activity.idle
	if g.Workers < 1 {
		g.Workers = defaultWorkers
	}
	if g.Interval <= 0 {
		g.Interval = 10 * time.Minute
	}
	if g.root, err = os.OpenRoot(cfg.Root); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			g.Close()
		}
	}()
	if g.lock, err = os.OpenFile(filepath.Join(cfg.Data, "lock"), os.O_CREATE|os.O_RDWR, 0600); err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(g.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.New("catalogue already open")
	}
	path := filepath.Join(cfg.Data, "catalogue.sqlite")
	if g.write, err = connect(path); err != nil {
		return nil, err
	}
	if err = g.write.c.script(schema); err != nil {
		return nil, err
	}
	if err = g.write.exec("INSERT OR IGNORE INTO settings VALUES('root',?)", cfg.Root); err != nil {
		return nil, err
	}
	// A new catalogue must never inherit cached images from reused numeric IDs.
	if err = g.write.exec("INSERT OR IGNORE INTO settings VALUES('cacheID',lower(hex(randomblob(16))))"); err != nil {
		return nil, err
	}
	settings, e := g.write.query("SELECT * FROM settings")
	if e != nil {
		return nil, e
	}
	for _, r := range settings {
		switch r.str("key") {
		case "cacheID":
			if len(r.str("value")) != 32 || filepath.Base(r.str("value")) != r.str("value") {
				return nil, errors.New("invalid cache ID")
			}
			g.Cache = filepath.Join(cfg.Cache, r.str("value"))
			if err = os.MkdirAll(filepath.Join(g.Cache, "renditions"), 0700); err != nil {
				return nil, err
			}
		case "root":
			if r.str("value") != cfg.Root {
				return nil, errors.New("catalogue belongs to another library")
			}
		case "paused":
			g.paused.Store(r.str("value") == "1")
		}
	}
	if e = g.write.exec("CREATE INDEX IF NOT EXISTS dedicated_camera_v1 ON assets(taken DESC,id DESC) WHERE " + dedicatedCamera); e != nil {
		return nil, e
	}
	if e = g.write.tx(migrateNames); e != nil {
		return nil, e
	}
	if e = g.write.exec("CREATE INDEX IF NOT EXISTS screen_month ON assets(live,screenshot,substr(taken,1,7),thumb)"); e != nil {
		return nil, e
	}
	if e = g.write.exec("CREATE INDEX IF NOT EXISTS camera_month ON assets(live,substr(taken,1,7),thumb) WHERE live=1 AND " + dedicatedCamera); e != nil {
		return nil, e
	}
	if e = g.write.tx(queueTinyBackfill); e != nil {
		return nil, e
	}
	// Cover existing libraries as well as assets reactivated since the last run.
	// Existing queued, failed and cancelled jobs keep their status.
	if e = g.write.exec(`INSERT OR IGNORE INTO jobs(kind,target)
 SELECT 'preview',id FROM assets WHERE live=1 AND preview=0 ORDER BY taken DESC,id DESC`); e != nil {
		return nil, e
	}
	if e = g.setupRiver(); e != nil {
		return nil, e
	}
	if e = g.setupPlaces(); e != nil {
		return nil, e
	}
	if g.read, err = connect(path); err != nil {
		return nil, err
	}
	// Keep status and facet scans from blocking interactive photo requests.
	g.read.pool.SetMaxOpenConns(4)
	g.read.pool.SetMaxIdleConns(4)
	if cfg.Models != "" {
		g.Models, e = filepath.Abs(cfg.Models)
		if e != nil {
			return nil, e
		}
		if inside(g.Root, g.Models) {
			return nil, errors.New("keep models outside the library")
		}
		for _, p := range []string{"yunet.onnx", "sface.onnx", "clip/model.onnx", "clip/vocab.json", "clip/merges.txt", "labels.txt"} {
			if i, e := os.Stat(filepath.Join(g.Models, p)); e == nil {
				g.modelVersion += p + stamp(i)
			}
		}
		if e = g.inference.open(g.Models); e != nil {
			return nil, e
		}
		if g.modelVersion == "" {
			return nil, errors.New("no local models found")
		}
	}
	ok = true
	return g, nil
}
func (g *Gallery) Close() {
	g.wg.Wait()
	g.gpu.release()
	g.inference.close()
	if g.read != nil {
		g.read.close()
	}
	if g.write != nil {
		g.write.close()
	}
	if g.root != nil {
		g.root.Close()
	}
	if g.lock != nil {
		g.lock.Close()
	}
}
func stamp(i fs.FileInfo) string {
	return fmt.Sprintf("%d:%d:%d", i.Size(), i.ModTime().UnixNano(), i.Sys().(*syscall.Stat_t).Ino)
}
func folder(p string) string {
	d := filepath.Dir(p)
	if d == "." {
		return ""
	}
	return d
}
func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}
func enqueue(c conn, kind string, target any, priority int) error {
	return c.exec("INSERT INTO jobs(kind,target,priority) VALUES(?,?,?) ON CONFLICT(kind,target) DO UPDATE SET status='queued',priority=excluded.priority,attempts=0,error='',available=0,finished=0,version=version+1", kind, target, priority)
}
func (g *Gallery) Scan() (err error) {
	defer g.notifyJobs()
	g.scanMu.Lock()
	defer g.scanMu.Unlock()
	g.scanning.Store(true)
	defer func() {
		g.scanning.Store(false)
		if err != nil {
			g.last.Store(err.Error())
		} else {
			g.last.Store(time.Now().Format(time.RFC3339))
		}
	}()
	if a, e := os.Stat(g.Root); e != nil {
		return e
	} else if b, e := g.root.Stat("."); e != nil || !os.SameFile(a, b) {
		return errors.New("library root changed, restart required")
	}
	type entry struct {
		path, stamp string
		size        int64
	}
	var files []entry
	dirs := map[string]string{}
	err = fs.WalkDir(g.root.FS(), ".", func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if p != "." && strings.HasPrefix(d.Name(), ".") && d.Name() != ".secret" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p == "." {
				p = ""
			}
			dirs[p] = ""
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		side := d.Name() == "album.yaml" || d.Name() == "alt.yaml" || d.Name() == "info.md" || d.Name() == ".secret"
		if !side && !isVideo(p) && (ext == "" || !strings.Contains("|.jpg|.jpeg|.png|.gif|.webp|.heic|.dng|.raf|", "|"+ext+"|")) {
			return nil
		}
		i, e := d.Info()
		if e != nil {
			return e
		}
		if side {
			dirs[folder(p)] += d.Name() + stamp(i)
		} else {
			files = append(files, entry{p, stamp(i), i.Size()})
		}
		return nil
	})
	if err != nil {
		return err
	}
	old, e := g.read.query("SELECT path,stamp,active,asset FROM files")
	if e != nil {
		return e
	}
	known := map[string]string{}
	previousAsset := map[string]int64{}
	for _, r := range old {
		if r.num("active") == 1 {
			known[r.str("path")] = r.str("stamp")
			previousAsset[r.str("path")] = r.num("asset")
		}
	}
	if len(files) == 0 && len(known) > 0 {
		return errors.New("empty library, keeping previous catalogue")
	}
	dirty := map[string]bool{}
	var changed []entry
	for _, f := range files {
		if known[f.path] != f.stamp {
			changed = append(changed, f)
			dirty[folder(f.path)] = true
		}
		delete(known, f.path)
	}
	for p := range known {
		dirty[folder(p)] = true
	}
	moved := map[string]any{}
	for _, r := range old {
		if _, removed := known[r.str("path")]; removed {
			moved[r.str("stamp")] = r["asset"]
		}
	}
	for len(changed) > 0 {
		n := min(len(changed), 250)
		err = g.write.tx(func(c conn) error {
			for _, f := range changed[:n] {
				id, reused := moved[f.stamp]
				if !reused {
					ids, e := c.query("INSERT INTO assets DEFAULT VALUES RETURNING id")
					if e != nil {
						return e
					}
					id = ids[0].num("id")
				}
				if e = c.exec("INSERT INTO files(path,folder,asset,size,stamp,public,active) VALUES(?,?,?,?,?,?,1) ON CONFLICT(path) DO UPDATE SET asset=excluded.asset,size=excluded.size,stamp=excluded.stamp,active=1", f.path, folder(f.path), id, f.size, f.stamp, flag(strings.HasPrefix(f.path, "public/"))); e != nil {
					return e
				}
				if oldID := previousAsset[f.path]; oldID != 0 && oldID != id {
					if e = refreshNames(c, oldID); e != nil {
						return e
					}
				}
				if reused {
					if e = queueReactivatedPreview(c, id); e != nil {
						return e
					}
					if e = refreshNames(c, id); e != nil {
						return e
					}
					if e = c.exec("UPDATE jobs SET status='queued',attempts=0,available=0 WHERE target=? AND kind<>'album' AND status='failed'", id); e != nil {
						return e
					}
					continue
				}
				if isVideo(f.path) {
					if e = c.exec("INSERT OR IGNORE INTO videos(asset) VALUES(?)", id); e != nil {
						return e
					}
				}
				var hints nameHints
				hints.add(f.path)
				if hints.date != "" || hints.screen {
					if e = hints.save(c, id); e != nil {
						return e
					}
				}
				for _, k := range []string{"metadata", "hash", "thumb", "preview"} {
					if e = enqueue(c, k, id, 0); e != nil {
						return e
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		changed = changed[n:]
	}
	return g.write.tx(func(c conn) error {
		for p := range known {
			if e := c.exec("UPDATE files SET active=0 WHERE path=?", p); e != nil {
				return e
			}
			if e := refreshNames(c, previousAsset[p]); e != nil {
				return e
			}
		}
		previous, e := c.query("SELECT path,stamp FROM albums WHERE active=1")
		if e != nil {
			return e
		}
		for _, r := range previous {
			p := r.str("path")
			s, exists := dirs[p]
			if !exists {
				if e = c.exec("UPDATE albums SET active=0 WHERE path=?", p); e != nil {
					return e
				}
			} else if !dirty[p] && s == r.str("stamp") {
				delete(dirs, p)
			}
		}
		for p, s := range dirs {
			if e = c.exec("INSERT INTO albums(path,parent,stamp,active) VALUES(?,?,?,1) ON CONFLICT(path) DO UPDATE SET active=1,stamp=excluded.stamp", p, folder(p), s); e != nil {
				return e
			}
			if e = enqueue(c, "album", p, 1); e != nil {
				return e
			}
		}
		profiles, e := topViews(c)
		if e != nil {
			return e
		}
		if len(profiles) > 0 {
			if e = c.exec("INSERT OR IGNORE INTO jobs(kind,target,model) SELECT 'rendition',id,? FROM assets WHERE live=1 ORDER BY id DESC LIMIT 250", profileKey(profiles)); e != nil {
				return e
			}
		}
		if g.Models != "" {
			return c.exec("INSERT INTO jobs(kind,target,model) SELECT 'analysis',id,? FROM assets WHERE live=1 AND hash IS NOT NULL AND id NOT IN (SELECT asset FROM videos) ON CONFLICT(kind,target) DO UPDATE SET status='queued',model=excluded.model,version=version+1,attempts=0,available=0 WHERE model<>excluded.model", g.modelVersion)
		}
		return nil
	})
}
func (g *Gallery) Trigger() {
	select {
	case g.trigger <- struct{}{}:
	default:
	}
}
func (g *Gallery) Start(ctx context.Context) error {
	if e := g.startRiver(ctx); e != nil {
		return e
	}
	if g.IdleAfter > 0 {
		g.touch()
		g.wg.Go(func() { g.monitorActivity(ctx) })
	}
	g.wg.Go(func() { g.watch(ctx) })
	g.wg.Go(func() { g.reviewClock(ctx) })
	g.Trigger()
	g.wg.Go(func() {
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if e := g.maintain(); e != nil {
					log.Println(e)
				}
			}
		}
	})
	g.wg.Go(func() {
		t := time.NewTicker(g.Interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-g.trigger:
			case <-t.C:
			}
			if e := g.Scan(); e != nil {
				log.Println(e)
			}
		}
	})
	return nil
}
