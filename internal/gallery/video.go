package gallery

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func isVideo(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v", ".mov", ".webm", ".mkv", ".avi", ".mts", ".m2ts", ".3gp":
		return true
	}
	return false
}
func posterSize(kind string) int {
	if kind == "thumb" {
		return 480
	}
	return 2048
}

// Match only a unique same-folder still/MOV pair. Keep both files independently
// addressable so a guessed association never expands a destructive operation.
func (g *Gallery) livePair(id int64) (int64, error) {
	files, e := g.read.query("SELECT path FROM files WHERE asset=? AND active=1", id)
	if e != nil || len(files) != 1 {
		return 0, e
	}
	name := files[0].str("path")
	ext := filepath.Ext(name)
	target := ".mov"
	if strings.EqualFold(ext, ".mov") {
		target = ".heic"
	} else if !strings.EqualFold(ext, ".heic") {
		return 0, nil
	}
	rows, e := g.read.query("SELECT asset FROM files WHERE folder=? AND active=1 AND path=? COLLATE NOCASE", folder(name), strings.TrimSuffix(name, ext)+target)
	if e != nil || len(rows) != 1 {
		return 0, e
	}
	return rows[0].num("asset"), nil
}

var iso6709 = regexp.MustCompile(`^([+-][0-9]{2}(?:\.[0-9]+)?)([+-][0-9]{3}(?:\.[0-9]+)?)(?:[+-]|/|$)`)

func movieTags(tags map[string]string) row {
	raw := row{"Tags": tags}
	for _, pair := range [][2]string{{"make", "Make"}, {"model", "Model"}, {"com.apple.quicktime.make", "Make"}, {"com.apple.quicktime.model", "Model"}} {
		if value := tags[pair[0]]; value != "" {
			raw[pair[1]] = value
		}
	}
	for _, key := range []string{"com.apple.quicktime.creationdate", "creation_time", "date"} {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05-0700", "2006-01-02 15:04:05"} {
			if d, e := time.Parse(layout, tags[key]); e == nil {
				raw["DateTimeOriginal"] = d.Format("2006:01:02 15:04:05")
				break
			}
		}
		if raw["DateTimeOriginal"] != nil {
			break
		}
	}
	for _, key := range []string{"com.apple.quicktime.location.ISO6709", "location", "location-eng"} {
		m := iso6709.FindStringSubmatch(tags[key])
		if m == nil {
			continue
		}
		lat, _ := strconv.ParseFloat(m[1], 64)
		lon, _ := strconv.ParseFloat(m[2], 64)
		if math.Abs(lat) <= 90 && math.Abs(lon) <= 180 {
			raw["GPSInfo"] = row{"GPSLatitude": []any{math.Abs(lat), 0.0, 0.0}, "GPSLongitude": []any{math.Abs(lon), 0.0, 0.0}, "GPSLatitudeRef": conditional(lat < 0, "S", "N"), "GPSLongitudeRef": conditional(lon < 0, "W", "E")}
			break
		}
	}
	return raw
}

func serveMovie(w http.ResponseWriter, r *http.Request, f *os.File) error {
	st, e := f.Stat()
	if e != nil {
		return e
	}
	mime := "video/mp4"
	switch strings.ToLower(filepath.Ext(f.Name())) {
	case ".webm":
		mime = "video/webm"
	case ".mov":
		mime = "video/quicktime"
	case ".mkv":
		mime = "video/x-matroska"
	case ".avi":
		mime = "video/x-msvideo"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Vary", "Cookie")
	http.ServeContent(w, r, "movie", st.ModTime(), f)
	return nil
}
func (g *Gallery) playVideo(w http.ResponseWriter, r *http.Request, id int64) error {
	rows, e := g.read.query("SELECT path,stamp,width,height FROM files JOIN assets ON assets.id=files.asset JOIN videos ON videos.asset=files.asset WHERE files.asset=? AND active=1 LIMIT 1", id)
	if e != nil {
		return e
	}
	if len(rows) == 0 {
		return os.ErrNotExist
	}
	f, e := g.root.Open(rows[0].str("path"))
	if e != nil {
		return e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || stamp(info) != rows[0].str("stamp") {
		return errors.New("source changed")
	}
	q := r.URL.Query()
	key := fmt.Sprint(id)
	// Pin each player to a representation, so a newly finished encode cannot
	// change the byte offsets of a running stream between range requests.
	if stream := q.Get("stream"); stream != "" {
		if stream == "original" {
			return serveMovie(w, r, f)
		}
		for _, edge := range edges {
			if stream == strconv.Itoa(edge) {
				cached, err := os.Open(g.variant(key, edge, true))
				if err != nil {
					return err
				}
				defer cached.Close()
				return serveMovie(w, r, cached)
			}
		}
		return os.ErrInvalid
	}
	name := g.bestVariant(key, requestedEdge(q, rows[0], 1920), true)
	if name == "" {
		name = g.variant(key, 1920, true)
	}
	if cached, err := os.Open(name); err == nil {
		defer cached.Close()
		for _, size := range edges {
			if name == g.variant(key, size, true) {
				w.Header().Set("X-Piktjure-Stream", strconv.Itoa(size))
				break
			}
		}
		return serveMovie(w, r, cached)
	}
	if !q.Has("compatible") {
		w.Header().Set("X-Piktjure-Stream", "original")
		return serveMovie(w, r, f)
	}
	state, e := g.read.query("SELECT status FROM jobs WHERE kind='transcode' AND target=?", id)
	if e != nil {
		return e
	}
	if len(state) > 0 && (state[0].str("status") == "failed" || state[0].str("status") == "cancelled") {
		return errors.New("transcode failed or cancelled, check Tasks")
	}
	if e = g.requestImage(r.Context(), "transcode", id); e != nil {
		return e
	}
	w.Header().Set("Retry-After", "2")
	w.WriteHeader(202)
	return nil
}
func (g *Gallery) playReview(w http.ResponseWriter, r *http.Request, f *os.File, s string) error {
	if !r.URL.Query().Has("compatible") {
		return serveMovie(w, r, f)
	}
	path := g.variant(fmt.Sprintf("review-%x", sha256.Sum256([]byte(s))), 1920, true)
	if _, e := os.Stat(path); os.IsNotExist(e) {
		if e = g.encodeMovie(r.Context(), f, path, 1920); e != nil {
			return e
		}
	}
	cached, e := os.Open(path)
	if e != nil {
		return e
	}
	defer cached.Close()
	return serveMovie(w, r, cached)
}
