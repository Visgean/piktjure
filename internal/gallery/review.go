package gallery

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const trashDir = ".piktjure-trash"
const retention = 30 * 24 * time.Hour
const grace = 24 * time.Hour

func reviewPhoto(p string) bool {
	if isVideo(p) {
		return true
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".heic", ".raf", ".dng", ".webp":
		return true
	}
	return false
}

// Pin both parents for no-overwrite moves. Never follow a symlink, including
// a replaced inbox, trash directory or intermediate library folder.
func reviewDir(path string) (*os.File, error) {
	fd, e := unix.Openat2(unix.AT_FDCWD, path, &unix.OpenHow{Flags: unix.O_DIRECTORY | unix.O_RDONLY | unix.O_CLOEXEC, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(fd), path), nil
}
func reviewed(dir *os.File, name, expected string) (*os.File, error) {
	fd, e := unix.Openat(int(dir.Fd()), name, unix.O_NOFOLLOW|unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), name)
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || stamp(st) != expected {
		f.Close()
		return nil, errors.New("photo changed, refresh before reviewing")
	}
	return f, nil
}
func (g *Gallery) reviewSource(base, p string) bool {
	if !filepath.IsLocal(p) || filepath.Clean(p) != p || !reviewPhoto(p) || strings.HasPrefix(p, ".") {
		return false
	}
	return base == g.Root || base != "" && base == g.Processing && filepath.Base(p) == p
}
func (g *Gallery) reviewList(view string) (row, error) {
	if view == "trash" {
		rows, e := g.read.query(`SELECT id,path,base,state,due,error,stamp,target FROM review WHERE state!='green' ORDER BY due DESC`)
		return row{"items": rows, "root": g.Root, "inbox": g.Processing}, e
	}
	if g.Processing == "" {
		return nil, errors.New("processing location disabled")
	}
	dir, e := reviewDir(g.Processing)
	if e != nil {
		return nil, fmt.Errorf("open %s: %w", g.Processing, e)
	}
	defer dir.Close()
	files, e := dir.Readdir(-1)
	if e != nil {
		return nil, e
	}
	marks, e := g.read.query("SELECT id,path,state,due,stamp,error FROM review WHERE base=? AND state IN ('green','red')", g.Processing)
	if e != nil {
		return nil, e
	}
	byName := map[string]row{}
	for _, r := range marks {
		byName[r.str("path")+"\x00"+r.str("stamp")] = r
	}
	items := []row{}
	for _, st := range files {
		name := st.Name()
		if !st.Mode().IsRegular() || !g.reviewSource(g.Processing, name) {
			continue
		}
		r := byName[name+"\x00"+stamp(st)]
		if r == nil || r.str("stamp") != stamp(st) {
			r = row{"path": name, "stamp": stamp(st), "state": ""}
		}
		r["size"] = st.Size()
		r["media"] = "photo"
		if isVideo(name) {
			r["media"] = "video"
		}
		r["screenshot"] = flag(screenName.MatchString(name))
		if date := filenameDate(name); date != "" {
			r["taken"] = date
			r["source"] = "filename"
		}
		items = append(items, r)
	}
	if err := g.reviewHints(items); err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(a, b row) int { return strings.Compare(a.str("path"), b.str("path")) })
	return row{"items": items, "root": g.Root, "inbox": g.Processing}, nil
}

func (g *Gallery) reviewImage(w http.ResponseWriter, r *http.Request, cached bool) error {
	q := r.URL.Query()
	base, p, s := g.Processing, q.Get("path"), q.Get("stamp")
	if id := q.Get("id"); id != "" {
		rows, e := g.read.query("SELECT * FROM review WHERE id=?", id)
		if e != nil {
			return e
		}
		if len(rows) != 1 {
			if cached {
				http.NotFound(w, r)
				return nil
			}
			return os.ErrNotExist
		}
		x := rows[0]
		base, p, s = x.str("base"), x.str("path"), x.str("stamp")
		if x.str("state") == "trash" || x.str("state") == "filed" {
			base, p = g.Root, x.str("target")
		}
		if !g.reviewSource(base, p) && !(base == g.Root && p == trashName(x)) {
			return os.ErrInvalid
		}
	} else if base == "" || filepath.Base(p) != p || !g.reviewSource(base, p) {
		return os.ErrInvalid
	}
	select {
	case g.reviewSlots <- struct{}{}:
		defer func() { <-g.reviewSlots }()
	case <-r.Context().Done():
		return r.Context().Err()
	}
	dir, e := reviewDir(filepath.Join(base, folder(p)))
	if e != nil {
		if cached {
			http.NotFound(w, r)
			return nil
		}
		return e
	}
	defer dir.Close()
	f, e := reviewed(dir, filepath.Base(p), s)
	if e != nil {
		if cached {
			http.NotFound(w, r)
			return nil
		}
		return e
	}
	defer f.Close()
	name := g.reviewCache(s)
	video := isVideo(p)
	thumb := video && !q.Has("play") || !video && q.Get("inline") != "1" && q.Get("large") != "1"
	if (cached || thumb) && serveReviewCache(w, name) {
		return nil
	}
	if cached {
		rows, err := g.read.query("SELECT asset FROM files WHERE stamp=? AND asset IS NOT NULL LIMIT 1", s)
		if err != nil {
			return err
		}
		if len(rows) > 0 && serveReviewCache(w, g.cache(rows[0].str("asset"), "thumb")) {
			return nil
		}
		if !video {
			if data := embeddedReviewJPEG(f); data != nil {
				reviewHeaders(w)
				_, err = w.Write(data)
				return err
			}
		}
		http.NotFound(w, r)
		return nil
	}
	if video {
		if q.Has("play") {
			return g.playReview(w, r, f, s)
		}
		m, err := g.poster(r.Context(), f, 360)
		if err != nil {
			return err
		}
		return g.sendReviewThumb(w, name, m.pixels, 82)
	}
	if q.Get("inline") == "1" {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		return g.fullPhoto(w, r, f, info)
	}
	m, e := openMedia(f, true)
	if e != nil {
		return e
	}
	if g.GPU {
		m.gpu = &g.gpu
	}
	size := 360
	if q.Get("large") == "1" {
		size = 2048
	}
	img, e := m.render(r.Context(), size)
	if e != nil {
		return e
	}
	if thumb {
		return g.sendReviewThumb(w, name, img, 85)
	}
	reviewHeaders(w)
	return jpeg.Encode(w, img, &jpeg.Options{Quality: 85})
}

func (g *Gallery) reviewAction(a row) (row, error) {
	g.reviewMu.Lock()
	defer g.reviewMu.Unlock()
	defer g.invalidateInbox()
	action := a.str("action")
	if action == "undo" || action == "file" {
		if e := g.reviewDueForRecovery(a.str("id")); e != nil {
			return nil, e
		}
		rows, e := g.read.query("SELECT * FROM review WHERE id=?", a.str("id"))
		if e != nil {
			return nil, e
		}
		if len(rows) != 1 {
			return nil, os.ErrNotExist
		}
		r := rows[0]
		if action == "undo" {
			switch r.str("state") {
			case "red", "green":
				return row{}, g.write.exec("DELETE FROM review WHERE id=?", r["id"])
			case "trash", "filed":
				return row{}, g.reviewMove(r, "restore", "")
			}
		} else if r.str("state") == "green" && r.str("base") == g.Processing {
			month, e := time.Parse("2006-01", a.str("month"))
			if e != nil {
				return nil, e
			}
			dest := filepath.Join(month.Format("2006"), "phone", month.Format("01"), r.str("path"))
			return row{}, g.reviewMove(r, "file", dest)
		}
		return nil, errors.New("review has changed, refresh")
	}
	base := g.Root
	if a.str("source") == "inbox" {
		base = g.Processing
	}
	p, s := a.str("path"), a.str("stamp")
	if !g.reviewSource(base, p) {
		return nil, os.ErrInvalid
	}
	if base == g.Root {
		rows, e := g.read.query("SELECT 1 FROM files WHERE path=? AND active=1 AND stamp=? AND asset=?", p, s, a["asset"])
		if e != nil {
			return nil, e
		}
		if len(rows) != 1 {
			return nil, errors.New("catalogue photo changed")
		}
	}
	dir, e := reviewDir(filepath.Join(base, folder(p)))
	if e != nil {
		return nil, e
	}
	defer dir.Close()
	f, e := reviewed(dir, filepath.Base(p), s)
	if e != nil {
		return nil, e
	}
	f.Close()
	if action == "clear" {
		return row{}, g.write.exec("DELETE FROM review WHERE base=? AND path=? AND stamp=? AND state IN ('red','green')", base, p, s)
	}
	due := int64(0)
	if action == "red" {
		due = time.Now().Add(grace).Unix()
	} else if action != "green" {
		return nil, os.ErrInvalid
	}
	var result row
	e = g.write.tx(func(c conn) error {
		rows, e := c.query(`INSERT INTO review(base,path,stamp,state,due) VALUES(?,?,?,?,?)
 ON CONFLICT(base,path,stamp) WHERE state IN ('green','red') DO UPDATE SET state=excluded.state,due=CASE WHEN review.state='red' AND excluded.state='red' THEN review.due ELSE excluded.due END,error=''
 RETURNING id,path,stamp,state,due`, base, p, s, action, due)
		if e == nil {
			result = rows[0]
		}
		return e
	})
	return result, e
}
func trashName(r row) string { return filepath.Join(trashDir, r.str("id")+filepath.Ext(r.str("path"))) }
func hashReview(f *os.File) (string, error) {
	h := sha256.New()
	_, e := io.Copy(h, f)
	return fmt.Sprintf("%x", h.Sum(nil)), e
}

// Persist intent before a rename. If the process stops between rename and
// commit, reconcile only the exact file at its recorded destination.
func (g *Gallery) reviewMove(r row, op, dest string) error {
	g.scanMu.Lock()
	defer g.scanMu.Unlock()
	base, p, id := r.str("base"), r.str("path"), r.str("id")
	if !g.reviewSource(base, p) {
		return errors.New("original location unavailable")
	}
	from, to := filepath.Join(base, p), filepath.Join(g.Root, dest)
	switch op {
	case "trash":
		dest = trashName(r)
		to = filepath.Join(g.Root, dest)
	case "restore", "purge":
		if r.str("state") == "trash" && r.str("target") != trashName(r) {
			return os.ErrInvalid
		}
		if !filepath.IsLocal(r.str("target")) {
			return os.ErrInvalid
		}
		from, to = filepath.Join(g.Root, r.str("target")), from
	}
	parent, e := reviewDir(filepath.Dir(from))
	if e != nil {
		return e
	}
	defer parent.Close()
	f, e := reviewed(parent, filepath.Base(from), r.str("stamp"))
	if e != nil {
		return e
	}
	defer f.Close()
	digest, e := hashReview(f)
	if e != nil {
		return e
	}
	if r.str("digest") != "" && r.str("digest") != digest {
		return errors.New("contents changed, leaving file in place")
	}
	var target *os.File
	if op != "purge" {
		if op != "restore" {
			if e = g.root.MkdirAll(folder(dest), 0755); e != nil {
				return e
			}
		}
		target, e = reviewDir(filepath.Dir(to))
		if e != nil {
			return e
		}
		defer target.Close()
	} else if r.str("state") != "trash" || r.num("due") <= 0 || r.num("due") > time.Now().Unix() || r.str("digest") == "" {
		return os.ErrInvalid
	}
	if e = g.write.exec("INSERT INTO review_moves VALUES(?,?,?,?)", id, op, dest, digest); e != nil {
		return e
	}
	check, e := reviewed(parent, filepath.Base(from), r.str("stamp"))
	if e == nil {
		check.Close()
		if op == "purge" {
			e = unix.Unlinkat(int(parent.Fd()), filepath.Base(from), 0)
		} else {
			e = unix.Renameat2(int(parent.Fd()), filepath.Base(from), int(target.Fd()), filepath.Base(to), unix.RENAME_NOREPLACE)
		}
	}
	if e != nil {
		if err := g.write.exec("DELETE FROM review_moves WHERE id=?", id); err != nil {
			return err
		}
		return fmt.Errorf("%s: %w", p, e)
	}
	return g.finishReview(r, op, dest, digest)
}
func (g *Gallery) finishReview(r row, op, dest, digest string) error {
	if op == "purge" {
		_ = os.Remove(g.reviewCache(r.str("stamp")))
	}
	// The filesystem watcher coalesces file events. Do not start a full
	// library scan for every photo in a batch.
	return g.write.tx(func(c conn) error {
		id := r.str("id")
		if op == "restore" && r.str("state") == "filed" {
			rows, e := c.query("UPDATE files SET active=0 WHERE path=? AND stamp=? RETURNING asset", r["target"], r["stamp"])
			if e != nil {
				return e
			}
			for _, loc := range rows {
				if e = refreshNames(c, loc["asset"]); e != nil {
					return e
				}
			}
			if e = c.exec("DELETE FROM review WHERE base=? AND path=? AND stamp=? AND state IN ('green','red')", g.Root, r["target"], r["stamp"]); e != nil {
				return e
			}
		}
		if r.str("base") == g.Root && (op == "trash" || op == "restore") {
			rows, e := c.query("UPDATE files SET active=? WHERE stamp=? AND path=? RETURNING asset", flag(op == "restore"), r["stamp"], r["path"])
			if e != nil {
				return e
			}
			for _, loc := range rows {
				if e = refreshNames(c, loc["asset"]); e != nil {
					return e
				}
			}
		}
		if op == "file" || op == "trash" {
			state := "trash"
			if op == "file" {
				state = "filed"
			}
			if e := c.exec("UPDATE review SET state=?,target=?,digest=?,due=?,error='' WHERE id=?", state, dest, digest, time.Now().Add(retention).Unix(), id); e != nil {
				return e
			}
		} else if e := c.exec("DELETE FROM review WHERE id=?", id); e != nil {
			return e
		}
		return c.exec("DELETE FROM review_moves WHERE id=?", id)
	})
}

func (g *Gallery) recoverReview(r row) error {
	g.scanMu.Lock()
	defer g.scanMu.Unlock()
	op, dest := r.str("op"), r.str("dest")
	if !g.reviewSource(r.str("base"), r.str("path")) {
		return os.ErrInvalid
	}
	src := filepath.Join(r.str("base"), r.str("path"))
	dst := filepath.Join(g.Root, dest)
	if op == "restore" || op == "purge" {
		dst, src = src, filepath.Join(g.Root, r.str("target"))
	}
	if st, e := os.Lstat(src); e == nil && stamp(st) == r.str("stamp") {
		return g.write.exec("DELETE FROM review_moves WHERE id=?", r["id"])
	} else if !os.IsNotExist(e) {
		return errors.New("source changed during recovery")
	}
	if op != "purge" {
		dir, e := reviewDir(filepath.Dir(dst))
		if e != nil {
			return e
		}
		defer dir.Close()
		f, e := reviewed(dir, filepath.Base(dst), r.str("stamp"))
		if e != nil {
			return e
		}
		defer f.Close()
		sum, e := hashReview(f)
		if e != nil || sum != r.str("checksum") {
			return errors.New("cannot verify interrupted move")
		}
	}
	return g.finishReview(r, op, dest, r.str("checksum"))
}

func (g *Gallery) reviewSweep(ctx context.Context) error {
	rows, e := g.read.query(`SELECT review.id FROM review LEFT JOIN review_moves USING(id)
 WHERE op IS NOT NULL OR (due>0 AND due<=unixepoch())`)
	if e != nil {
		return e
	}
	for _, item := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		g.reviewMu.Lock()
		err := g.reviewDue(item.str("id"))
		if err != nil {
			log.Print("Review: ", err)
			if e = g.write.exec("UPDATE review SET error=? WHERE id=?", err.Error(), item["id"]); e != nil {
				g.reviewMu.Unlock()
				return e
			}
		}
		g.reviewMu.Unlock()
	}
	return nil
}
func (g *Gallery) reviewDueForRecovery(id string) error {
	rows, e := g.read.query("SELECT review.*,op,dest,review_moves.digest checksum FROM review JOIN review_moves USING(id) WHERE review.id=?", id)
	if e != nil || len(rows) == 0 {
		return e
	}
	return g.recoverReview(rows[0])
}
func (g *Gallery) reviewDue(id string) error {
	rows, e := g.read.query(`SELECT review.*,op,dest,review_moves.digest checksum FROM review LEFT JOIN review_moves USING(id) WHERE review.id=?`, id)
	if e != nil || len(rows) == 0 {
		return e
	}
	r := rows[0]
	if r["op"] != nil {
		return g.recoverReview(r)
	}
	if r.num("due") <= 0 || r.num("due") > time.Now().Unix() {
		return nil
	}
	switch r.str("state") {
	case "red":
		return g.reviewMove(r, "trash", "")
	case "trash":
		return g.reviewMove(r, "purge", "")
	case "filed":
		_ = os.Remove(g.reviewCache(r.str("stamp")))
		return g.write.exec("DELETE FROM review WHERE id=?", id)
	}
	return nil
}
func (g *Gallery) reviewClock(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if e := g.reviewSweep(ctx); e != nil && ctx.Err() == nil {
			log.Print(e)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
