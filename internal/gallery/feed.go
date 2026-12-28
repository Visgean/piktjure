package gallery

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Processing entries never become catalogue assets until filed. Reserve
// negative, JS-safe IDs for the lifetime of a particular path and stamp.
type inboxFeed struct {
	sync.Mutex
	changes  atomic.Uint64
	items    map[int64]row
	expires  time.Time
	modified time.Time
}

func (g *Gallery) invalidateInbox() {
	g.feed.Lock()
	g.feed.expires = time.Time{}
	g.feed.changes.Add(1)
	g.feed.Unlock()
}

func (g *Gallery) feedItems() map[int64]row {
	if g.Processing == "" {
		return nil
	}
	g.feed.Lock()
	defer g.feed.Unlock()
	st, err := os.Stat(g.Processing)
	if err != nil {
		return nil
	}
	if time.Now().Before(g.feed.expires) && g.feed.modified.Equal(st.ModTime()) {
		return g.feed.items
	}
	listing, err := g.reviewList("inbox")
	if err != nil {
		return nil
	}
	items := map[int64]row{}
	for _, item := range listing["items"].([]row) {
		if item.str("state") == "red" {
			continue
		}
		hash := sha256.Sum256([]byte(g.Processing + "\x00" + item.str("path") + "\x00" + item.str("stamp")))
		id := -1 - int64(binary.BigEndian.Uint64(hash[:])>>12)
		item["id"] = id
		item["label"] = item["state"]
		if item["media"] == "video" && item["duration"] == nil {
			item["duration"] = 0
		}
		items[id] = item
	}
	g.feed.items = items
	g.feed.modified = st.ModTime()
	g.feed.expires = time.Now().Add(15 * time.Second)
	return items
}

// Only the main timeline opts in. Do not mix unknown camera, location,
// face or other catalogue-only metadata into filtered searches.
func (g *Gallery) feedFilter(q url.Values, f filter) (filter, map[int64]row, error) {
	if q.Get("inbox") != "1" {
		return f, nil, nil
	}
	for key := range q {
		switch key {
		case "inbox", "sort", "year", "month", "from", "to", "period", "screenshot", "grid", "compact", "limit", "offset", "around":
		default:
			return f, nil, nil
		}
	}
	items := g.feedItems()
	if len(items) == 0 {
		return f, nil, nil
	}
	// Apply the same date and screenshot conditions to both sets. SQLite
	// merges them before LIMIT/OFFSET so pages and neighbors agree.
	type entry struct {
		ID         int64
		Taken      any
		Screenshot any
	}
	pending := make([]entry, 0, len(items))
	for id, item := range items {
		if period := q.Get("period"); period != "" {
			date := item.str("taken")
			if !(period == "undated" && date == "") && !strings.HasPrefix(date, period) {
				continue
			}
		}
		pending = append(pending, entry{id, item["taken"], item["screenshot"]})
	}
	if len(pending) == 0 {
		return f, nil, nil
	}
	raw, err := json.Marshal(pending)
	if err != nil {
		return f, nil, err
	}
	where := strings.TrimPrefix(f.sql, " FROM assets a WHERE live=1")
	merged := filter{sql: ` FROM (SELECT a.id,taken,thumb` + f.sql + `
 UNION ALL SELECT id,taken,0 FROM (SELECT value->>'ID' id,value->>'Taken' taken,value->>'Screenshot' screenshot FROM json_each(?)) a WHERE 1` + where + `) a WHERE 1`}
	merged.args = append(append(merged.args, f.args...), string(raw))
	merged.args = append(merged.args, f.args...)
	return merged, items, nil
}

func (g *Gallery) feedGrid(q url.Values, columns string) ([]row, error) {
	if q.Get("inbox") != "1" {
		return g.photoRows(q, columns)
	}
	f, err := g.buildFilter(q, true)
	if err != nil {
		return nil, err
	}
	merged, items, err := g.feedFilter(q, f)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return g.photoRows(q, columns)
	}
	order := "taken DESC,a.id DESC"
	if q.Get("sort") == "oldest" {
		order = "taken ASC NULLS LAST,a.id"
	}
	page, err := g.read.query("SELECT a.id"+merged.sql+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(merged.args, intParam(q, "limit", 120, 1, 500), intParam(q, "offset", 0, 0, 10000000))...)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, r := range page {
		if id := r.num("id"); id > 0 {
			ids = append(ids, id)
		}
	}
	raw, _ := json.Marshal(ids)
	rows, err := g.read.query("SELECT "+columns+` FROM assets a JOIN files f ON f.rowid=(SELECT f2.rowid FROM files f2 WHERE f2.asset=a.id AND f2.active=1 ORDER BY f2.public DESC LIMIT 1) WHERE a.id IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return nil, err
	}
	byID := map[int64]row{}
	for _, r := range rows {
		byID[r.num("id")] = r
	}
	out := make([]row, 0, len(page))
	for _, r := range page {
		id := r.num("id")
		if item := items[id]; item != nil {
			tile := row{}
			for _, key := range []string{"id", "path", "stamp", "taken", "duration", "label"} {
				tile[key] = item[key]
			}
			if data, err := os.ReadFile(g.reviewCache(item.str("stamp"))); err == nil {
				tile["tiny"] = data
			}
			out = append(out, tile)
		} else if photo := byID[id]; photo != nil {
			out = append(out, photo)
		}
	}
	return out, nil
}

// Resolve a temporary ID through the current inbox, then use the same
// no-symlink, stamp-checked access as Processing. Ignore caller paths.
func (g *Gallery) feedPhoto(w http.ResponseWriter, r *http.Request, id int64, kind string) (any, error) {
	item := g.feedItems()[id]
	if item == nil {
		http.NotFound(w, r)
		return nil, nil
	}
	q := url.Values{"path": {item.str("path")}, "stamp": {item.str("stamp")}}
	switch kind {
	case "":
		return item, nil
	case "thumb", "cached-thumb":
	case "preview":
		q.Set("large", "1")
	case "original":
		q.Set("inline", "1")
	default:
		http.NotFound(w, r)
		return nil, nil
	}
	r = r.Clone(r.Context())
	r.URL.RawQuery = q.Encode()
	return nil, g.reviewImage(w, r, kind == "cached-thumb")
}
