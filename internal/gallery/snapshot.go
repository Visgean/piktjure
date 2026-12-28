package gallery

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// Build a fresh database. Copying or pruning the source database risks
// disclosing excluded columns, inactive files and old content on free pages.
// All source reads use one read-only attachment and one deferred transaction.
const snapshotSQL = `
PRAGMA main.user_version=1;
CREATE TABLE library(id TEXT PRIMARY KEY);
INSERT INTO library SELECT value FROM src.settings WHERE key='cacheID';
CREATE TABLE assets(
 id INTEGER PRIMARY KEY,hash TEXT,taken TEXT,source TEXT,camera TEXT,lens TEXT,make TEXT,
 iso REAL,focal REAL,aperture REAL,shutter REAL,width INTEGER,height INTEGER,lat REAL,lon REAL,
 category TEXT,screenshot INTEGER,thumb INTEGER,dedicated INTEGER,duration REAL,codec TEXT,
 place TEXT,cc TEXT,admin1 TEXT,admin2 TEXT,place_lat REAL,place_lon REAL,place_source TEXT,observed TEXT);
INSERT INTO assets SELECT a.id,a.hash,a.taken,a.source,a.camera,a.lens,a.make,
 a.iso,a.focal,a.aperture,a.shutter,a.width,a.height,a.lat,a.lon,a.category,a.screenshot,a.thumb,
 CASE WHEN ` + dedicatedCamera + ` THEN 1 ELSE 0 END,v.duration,v.codec,` + placeFields + `,ap.observed
 FROM src.assets a LEFT JOIN src.videos v ON v.asset=a.id
 LEFT JOIN src.asset_places ap ON ap.asset=a.id LEFT JOIN src.place_names pn ON pn.location=ap.location
 WHERE a.live=1 AND EXISTS(SELECT 1 FROM src.files f WHERE f.asset=a.id AND f.active=1)
 ORDER BY a.id;
CREATE TABLE files(path TEXT PRIMARY KEY,folder TEXT,asset INTEGER,size INTEGER,public INTEGER,description TEXT,alt TEXT,pos INTEGER);
INSERT INTO files SELECT f.path,f.folder,f.asset,f.size,f.public,f.description,f.alt,f.pos
 FROM src.files f JOIN main.assets a ON a.id=f.asset WHERE f.active=1 ORDER BY f.rowid;
CREATE TABLE notes(asset INTEGER,source TEXT,text TEXT,PRIMARY KEY(asset,source));
INSERT INTO notes SELECT n.asset,n.source,n.text FROM src.notes n JOIN main.assets a ON a.id=n.asset ORDER BY n.asset,n.source;
CREATE TABLE faces(id INTEGER PRIMARY KEY,asset INTEGER,box TEXT,name TEXT,confirmed INTEGER);
INSERT INTO faces SELECT f.id,f.asset,f.box,f.name,f.confirmed FROM src.faces f JOIN main.assets a ON a.id=f.asset ORDER BY f.id;
CREATE TABLE saved(name TEXT PRIMARY KEY,query TEXT);
INSERT INTO saved SELECT name,query FROM src.saved ORDER BY name;
CREATE INDEX timeline ON assets(taken DESC,id DESC);
CREATE INDEX locations ON files(asset);
CREATE INDEX folders ON files(folder,pos,path);
CREATE INDEX regions ON faces(asset);
CREATE INDEX people ON faces(name,asset);
CREATE TABLE albums(path TEXT PRIMARY KEY,secret INTEGER,collect TEXT,count INTEGER,cover INTEGER);
`

// Rank direct covers the same way as the folder browser. Propagate one
// candidate per folder to ancestors, breaking descendant ties by path.
const snapshotAlbums = `
WITH RECURSIVE
 dirs AS (SELECT path,parent,secret,meta FROM src.albums WHERE active=1),
 ranked AS (
 SELECT f.folder,a.id,count(*) OVER(PARTITION BY f.folder) AS n,
 row_number() OVER(PARTITION BY f.folder ORDER BY CASE
 WHEN f.path=(CASE WHEN f.folder='' THEN '' ELSE f.folder||'/' END)||json_extract(b.meta,'$.cover') THEN -2
 WHEN lower(f.path) GLOB (CASE WHEN f.folder='' THEN '' ELSE lower(f.folder)||'/' END)||'main.*' THEN -1
 ELSE coalesce(abs(a.width*1.0/a.height-1.77778),100) END,f.path) AS rn
 FROM main.files f JOIN main.assets a ON a.id=f.asset JOIN dirs b ON b.path=f.folder),
 tree(path,folder,n,id) AS (
 SELECT folder,folder,n,id FROM ranked WHERE rn=1
 UNION ALL
 SELECT d.parent,t.folder,t.n,t.id FROM tree t JOIN dirs d ON d.path=t.path
 WHERE length(d.parent)<length(d.path)),
 totals AS (SELECT path,sum(n) OVER(PARTITION BY path) AS n,id,
 row_number() OVER(PARTITION BY path ORDER BY (folder=path) DESC,folder) AS rn FROM tree)
INSERT INTO main.albums
 SELECT d.path,d.secret,nullif(d.meta->'$.collect','null'),coalesce(t.n,0),t.id
 FROM dirs d LEFT JOIN totals t ON d.path=t.path AND t.rn=1 ORDER BY d.path;
`

func (g *Gallery) buildSnapshot(ctx context.Context, path string) error {
	output, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer output.Close()
	tx, err := output.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	source := url.URL{Scheme: "file", Path: filepath.Join(g.Data, "catalogue.sqlite"), RawQuery: "mode=ro"}
	if _, err = tx.ExecContext(ctx, "ATTACH DATABASE ? AS src", source.String()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, snapshotSQL+snapshotAlbums); err != nil {
		return err
	}
	return tx.Commit()
}

func (g *Gallery) serveSnapshot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !g.snapshotMu.TryLock() {
		w.Header().Set("Retry-After", "3")
		http.Error(w, "Snapshot busy", 503)
		return
	}
	defer g.snapshotMu.Unlock()
	fail := func() { http.Error(w, "Catalogue snapshot unavailable", 500) }
	dir, err := os.MkdirTemp("", "piktjure-sync-")
	if err != nil {
		fail()
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "catalogue.sqlite")
	if err = g.buildSnapshot(r.Context(), path); err != nil {
		fail()
		return
	}
	f, err := os.Open(path)
	if err != nil {
		fail()
		return
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		fail()
		return
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		fail()
		return
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, h.Sum(nil)))
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", `attachment; filename="catalogue.sqlite"`)
	http.ServeContent(w, r, "catalogue.sqlite", time.Time{}, f)
}
