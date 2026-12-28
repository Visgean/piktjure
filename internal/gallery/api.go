package gallery

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const prefix = "/api/v1/"

// Only client-side gallery routes serve the app shell. Missing assets and
// unknown API paths keep their normal error responses.
func galleryPath(path string) bool {
	switch path {
	case "/", "/photos", "/videos", "/folders", "/cameras", "/public", "/screenshots", "/map", "/equipment", "/collections", "/people", "/tasks", "/settings", "/processing", "/trash":
		return true
	}
	if strings.HasPrefix(path, "/folders/") {
		return true
	}
	if id, ok := strings.CutPrefix(path, "/photos/"); ok {
		n, e := strconv.ParseUint(strings.TrimPrefix(id, "inbox-"), 10, 53)
		return e == nil && n > 0
	}
	return false
}

func (g *Gallery) routes(web fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		v, e := g.api(w, r)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		if v != nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
	})
	if web != nil {
		files := http.FileServerFS(web)
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if galleryPath(r.URL.Path) {
				r = r.Clone(r.Context())
				r.URL.Path = "/"
				r.URL.RawPath = ""
			}
			files.ServeHTTP(w, r)
		})
	}
	return mux
}

// Grid batches mix JPEGs with mutable labels, paths and ordering. Always
// validate a stored response before using it after a catalogue change.
func (g *Gallery) serveGrid(w http.ResponseWriter, r *http.Request, q url.Values) error {
	var rows []row
	var err error
	if q.Get("grid") == "cached" && q.Get("compact") != "1" {
		rows, err = g.cachedRows(r, false)
	} else {
		rows, err = g.gridPage(r.Context(), q)
	}
	if err != nil {
		return err
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(data))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Add("Vary", "Cookie")
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if r.Method != "HEAD" {
		_, _ = w.Write(data)
	}
	return nil
}

func (g *Gallery) status() (row, error) {
	stats, e := g.read.query(`WITH recent AS (
        SELECT kind,count(*) n FROM jobs INDEXED BY recent
        WHERE finished>unixepoch()-60 AND status='done' GROUP BY kind
    )
    SELECT totals.kind,status,totals.n,coalesce(recent.n,0) recent
    FROM (SELECT kind,status,count(*) n FROM jobs GROUP BY status,kind) totals
    LEFT JOIN recent ON recent.kind=totals.kind AND status='done'`)
	if e != nil {
		return nil, e
	}
	failed, e := g.read.query("SELECT kind,target,error,attempts,(SELECT path FROM files WHERE asset=jobs.target AND active=1 LIMIT 1) path FROM jobs WHERE status='failed' LIMIT 100")
	var inboxVersion string
	if g.Processing != "" {
		if st, err := os.Stat(g.Processing); err == nil {
			inboxVersion = fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), g.feed.changes.Load())
		}
	}
	return row{"inboxVersion": inboxVersion, "queues": stats, "failed": failed, "paused": g.paused.Load(), "scanning": g.scanning.Load(), "last": g.last.Load(), "root": g.Root, "workers": g.workerLimit(), "max_workers": g.Workers, "idle": g.activity.idle.Load(), "gpu_counts": g.gpu.counts(), "resize": g.gpu.status(g.GPU, g.activity.idle.Load()), "data": g.Data, "cache": g.Cache}, e
}
func (g *Gallery) api(w http.ResponseWriter, r *http.Request) (any, error) {
	path := strings.TrimPrefix(r.URL.Path, prefix)
	if path == "sync/catalogue.sqlite" && (r.Method == "GET" || r.Method == "HEAD") {
		g.serveSnapshot(w, r)
		return nil, nil
	}
	if r.Method == "PUT" && strings.HasPrefix(path, "sync/") {
		g.syncEdit(w, r, strings.TrimPrefix(path, "sync/"))
		return nil, nil
	}
	q := r.URL.Query()
	cacheOnly := path == "photos/cached-thumbs" || path == "photos/thumb-manifest" || path == "photos" && q.Get("grid") == "cached" || strings.HasSuffix(path, "/cached-thumb")
	if !cacheOnly && path != "events" && path != "index/status" {
		g.touch()
	}
	if path == "activity" && r.Method == "POST" {
		w.WriteHeader(http.StatusNoContent)
		return nil, nil
	}
	if r.Method == "POST" {
		if path == "faces/assign" {
			return g.assignFaces(w, r)
		}
		if path == "photos/cached-thumbs" {
			return nil, g.cachedThumbs(w, r)
		}
		if path == "photos/match" || path == "apple/photos" {
			return g.nativeImport(path, http.MaxBytesReader(w, r.Body, 1<<20))
		}
		var a row
		if r.ContentLength != 0 {
			if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&a); e != nil {
				return nil, e
			}
		}
		switch path {
		case "viewport":
			return g.recordView(a)
		case "review":
			return g.reviewAction(a)
		case "display":
			return g.saveDisplay(a)
		case "index/rescan":
			g.Trigger()
		case "jobs/pause", "jobs/resume":
			pause := path == "jobs/pause"
			return row{"ok": true}, g.setPaused(r.Context(), pause)
		case "jobs/retry", "jobs/cancel", "jobs/reprocess":
			clause := "status='failed'"
			if path == "jobs/cancel" {
				clause = "status IN ('queued','running')"
			} else if path == "jobs/reprocess" {
				clause = "1"
			}
			args := []any{}
			for _, key := range []string{"kind", "target"} {
				if v, ok := a[key]; ok {
					clause += " AND " + key + "=?"
					args = append(args, v)
				}
			}
			if folder, ok := a["folder"]; ok {
				clause += " AND target IN (SELECT CAST(asset AS TEXT) FROM files WHERE folder=? AND active=1)"
				args = append(args, folder)
			}
			return row{"ok": true}, g.control(r.Context(), clause, args, path == "jobs/cancel")
		case "saved":
			if a.str("name") == "" {
				return nil, errors.New("name required")
			}
			if a["delete"] == true {
				return row{}, g.write.exec("DELETE FROM saved WHERE name=?", a["name"])
			}
			return row{}, g.write.exec("INSERT OR REPLACE INTO saved VALUES(?,?)", a["name"], a.str("query"))
		case "annotations":
			source := a.str("source")
			if source == "" {
				source = "manual"
			}
			return row{}, g.write.tx(func(c conn) error {
				if e := c.exec("INSERT OR REPLACE INTO notes SELECT id,?,? FROM assets WHERE id=?", source, a.str("text"), a["id"]); e != nil {
					return e
				}
				return c.exec("UPDATE files SET asset=asset WHERE asset=?", a["id"])
			})
		case "people/visibility":
			return g.personVisibility(a)
		case "faces/name":
			return row{}, g.nameFace(a)
		case "analysis":
			return g.analysis(a)
		default:
			http.NotFound(w, r)
			return nil, nil
		}
		return row{"ok": true}, nil
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return nil, nil
	}
	switch path {
	case "review":
		return g.reviewList(q.Get("view"))
	case "review/image", "review/cached-thumb":
		return nil, g.reviewImage(w, r, path == "review/cached-thumb")
	case "viewports":
		return g.read.query("SELECT width,height,views FROM viewports ORDER BY views DESC,last DESC LIMIT 10")
	case "openapi.json":
		return specification(), nil
	case "display":
		return g.display()
	case "places/day":
		return g.placeDay(q.Get("date"))
	case "timeline":
		return g.timeline(q)
	case "photos/thumb-manifest":
		return g.cachedRows(r, true)
	case "photos":
		if q.Get("grid") == "cached" {
			return nil, g.serveGrid(w, r, q)
		}
		if q.Has("around") {
			return g.photoRows(q, "a.id")
		}
		if q.Get("grid") == "1" {
			return nil, g.serveGrid(w, r, q)
		}
		return g.photos(q)
	case "facets":
		return g.facets(q)
	case "map":
		return g.clusters(q)
	case "folders", "albums":
		return g.albums()
	case "index/status":
		return g.status()
	case "saved":
		return g.read.query("SELECT * FROM saved ORDER BY name")
	case "people":
		return g.people(q.Get("hidden"))
	case "faces/unassigned":
		return g.unassigned(q)
	case "similar":
		return g.similar(q.Get("id"))
	case "events":
		w.Header().Set("Content-Type", "text/event-stream")
		sentIdle := false
		for {
			if valid, ok := r.Context().Value(sessionCheckKey{}).(func() bool); ok && !valid() {
				return nil, nil
			}
			if sentIdle && g.activity.idle.Load() {
				fmt.Fprint(w, ": idle\n\n")
			} else {
				state, e := g.status()
				if e != nil {
					return nil, nil
				}
				sentIdle = state["idle"] == true
				b, _ := json.Marshal(state)
				fmt.Fprintf(w, "data: %s\n\n", b)
			}
			if http.NewResponseController(w).Flush() != nil {
				return nil, nil
			}
			select {
			case <-r.Context().Done():
				return nil, nil
			case <-time.After(4 * time.Second):
			}
		}
	}
	parts := strings.Split(path, "/")
	if len(parts) >= 2 && parts[0] == "photos" {
		id, e := strconv.ParseInt(parts[1], 10, 64)
		if e == nil && id < 0 && len(parts) <= 3 {
			kind := ""
			if len(parts) == 3 {
				kind = parts[2]
			}
			return g.feedPhoto(w, r, id, kind)
		}
		if e != nil || id < 1 {
			return nil, errors.New("invalid id")
		}
		k := ""
		if len(parts) == 3 {
			k = parts[2]
		}
		if k == "video" {
			return nil, g.playVideo(w, r, id)
		}
		if k == "cached-thumb" || k == "thumb" || k == "thumbnail" || k == "preview" || k == "original" {
			if k == "thumbnail" {
				k = "thumb"
			}
			return nil, g.media(w, r, id, k)
		}
		rows, e := g.read.query("SELECT a.*,"+videoFields+","+placeFields+" FROM assets a "+placeJoin+" WHERE a.id=?", id)
		if e != nil {
			return nil, e
		}
		if len(rows) == 0 {
			http.NotFound(w, r)
			return nil, nil
		}
		item := rows[0]
		if k == "exif" {
			if item["exif"] == nil {
				return row{}, nil
			}
			return json.RawMessage(item.str("exif")), nil
		}
		delete(item, "exif")
		metadata, err := g.read.query("SELECT metadata FROM apple_metadata WHERE asset=?", id)
		if err != nil {
			return nil, err
		}
		if len(metadata) > 0 {
			item["apple_photos"] = json.RawMessage(metadata[0].str("metadata"))
		}
		for key, sql := range map[string]string{"locations": `SELECT path,size,public,description,alt,stamp,
 (SELECT state FROM review WHERE base=(SELECT value FROM settings WHERE key='root') AND path=files.path AND stamp=files.stamp AND state IN ('green','red')) label
 FROM files WHERE asset=? AND active=1 ORDER BY path`, "notes": "SELECT source,text FROM notes WHERE asset=?", "faces": "SELECT id,box,name,confirmed,model FROM faces WHERE asset=?"} {
			if item[key], e = g.read.query(sql, id); e != nil {
				return nil, e
			}
		}
		if paired, err := g.livePair(id); err == nil && paired != 0 {
			item["paired"] = paired
		}
		return item, nil
	}
	if strings.HasPrefix(path, "tiles/") && len(parts) == 4 {
		for _, part := range parts[1:] {
			if _, e := strconv.ParseUint(strings.TrimSuffix(part, ".png"), 10, 32); e != nil {
				return nil, e
			}
		}
		http.ServeFile(w, r, filepath.Join(g.Data, path))
		return nil, nil
	}
	http.NotFound(w, r)
	return nil, nil
}

// fullPhoto receives a stamp-checked file. Stream web formats unchanged.
// Only one full-size conversion at a time may allocate a large pixel buffer.
func (g *Gallery) fullPhoto(w http.ResponseWriter, r *http.Request, f *os.File, info os.FileInfo) error {
	ext := strings.ToLower(filepath.Ext(f.Name()))
	contentType := map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp"}[ext]
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", "inline")
		http.ServeContent(w, r, f.Name(), info.ModTime(), f)
		return nil
	}
	if ext != ".heic" && ext != ".dng" && ext != ".raf" {
		return errors.New("unsupported photo format")
	}
	select {
	case g.fullRender <- struct{}{}:
		defer func() { <-g.fullRender }()
	case <-r.Context().Done():
		return r.Context().Err()
	}
	m, e := openMedia(f, true)
	if e != nil {
		return e
	}
	// HEIC is already decoded and oriented. Avoid a second full-size RGBA buffer.
	img := m.pixels
	if img == nil || m.orientation != 1 || len(m.profile) > 0 {
		img, e = m.render(r.Context(), max(m.w, m.h))
		if e != nil {
			return e
		}
	}
	if err := r.Context().Err(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Disposition", "inline")
	return jpeg.Encode(w, img, &jpeg.Options{Quality: 96})
}

func (g *Gallery) media(w http.ResponseWriter, r *http.Request, id int64, k string) error {
	rows, e := g.read.query("SELECT path,stamp,width,height FROM files JOIN assets ON assets.id=files.asset WHERE active=1 AND asset=? LIMIT 1", id)
	if e != nil {
		return e
	}
	if len(rows) == 0 {
		http.NotFound(w, r)
		return nil
	}
	var file *os.File
	if k == "original" {
		p := rows[0].str("path")
		file, e = g.root.Open(p)
		if e != nil {
			return e
		}
		defer file.Close()
		info, e := file.Stat()
		if e != nil || stamp(info) != rows[0].str("stamp") {
			return errors.New("source changed")
		}
		if r.URL.Query().Get("inline") == "1" && !isVideo(p) {
			return g.fullPhoto(w, r, file, info)
		}
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filepath.Base(p)))
		http.ServeContent(w, r, p, info.ModTime(), file)
		return nil
	}
	cachedOnly := k == "cached-thumb"
	if cachedOnly {
		k = "thumb"
	}
	name := g.cache(fmt.Sprint(id), k)
	if k == "preview" && (r.URL.Query().Has("edge") || r.URL.Query().Has("vw")) {
		if fit := g.bestVariant(fmt.Sprint(id), requestedEdge(r.URL.Query(), rows[0], 2048), false); fit != "" {
			name = fit
		}
	}
	file, e = os.Open(name)
	if e != nil {
		if cachedOnly {
			http.NotFound(w, r)
			return nil
		}
		e = g.requestImage(r.Context(), k, id)
		if e != nil {
			return e
		}
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(202)
		return nil
	}
	defer file.Close()
	i, e := file.Stat()
	if e != nil {
		return e
	}
	if cachedOnly && (!i.Mode().IsRegular() || i.Size() == 0) {
		http.NotFound(w, r)
		return nil
	}
	// Full thumbnails are stable per asset. A preview may be upgraded
	// shortly after the first request as viewport variants finish.
	if k == "thumb" {
		w.Header().Set("Cache-Control", "private, max-age=86400, must-revalidate")
	} else {
		w.Header().Set("Cache-Control", "private, max-age=300, must-revalidate")
	}
	w.Header().Add("Vary", "Cookie")
	w.Header().Set("ETag", derivativeTag(i))
	http.ServeContent(w, r, name, i.ModTime(), file)
	return nil
}
