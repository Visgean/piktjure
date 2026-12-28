PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY,value TEXT);
CREATE TABLE IF NOT EXISTS assets(
 id INTEGER PRIMARY KEY AUTOINCREMENT, hash TEXT UNIQUE, live INTEGER DEFAULT 0, taken TEXT, source TEXT,
 camera TEXT,lens TEXT,make TEXT,iso REAL,focal REAL,aperture REAL,shutter REAL,
 width INTEGER,height INTEGER,lat REAL,lon REAL,exif TEXT,category TEXT,
 thumb INTEGER DEFAULT 0,preview INTEGER DEFAULT 0);
CREATE INDEX IF NOT EXISTS timeline ON assets(taken DESC,id DESC);
CREATE INDEX IF NOT EXISTS camera ON assets(camera,taken);
CREATE INDEX IF NOT EXISTS lens ON assets(lens,taken);
CREATE INDEX IF NOT EXISTS years ON assets(substr(taken,1,4));
CREATE TABLE IF NOT EXISTS files(path TEXT PRIMARY KEY,folder TEXT,asset INTEGER,size INTEGER,stamp TEXT,
 public INTEGER,active INTEGER,description TEXT DEFAULT '',alt TEXT DEFAULT '',pos INTEGER);
CREATE INDEX IF NOT EXISTS file_stamp ON files(stamp);
CREATE INDEX IF NOT EXISTS locations ON files(asset,active);
CREATE INDEX IF NOT EXISTS folders ON files(folder,active);
CREATE INDEX IF NOT EXISTS published ON files(public,active,asset);
CREATE TABLE IF NOT EXISTS albums(path TEXT PRIMARY KEY,parent TEXT,stamp TEXT,info TEXT DEFAULT '',meta TEXT DEFAULT '{}',secret INTEGER DEFAULT 0,active INTEGER);
CREATE INDEX IF NOT EXISTS children ON albums(parent,active);
CREATE TABLE IF NOT EXISTS apple_metadata(asset INTEGER PRIMARY KEY,metadata TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS notes(asset INTEGER,source TEXT,text TEXT,PRIMARY KEY(asset,source));
CREATE TABLE IF NOT EXISTS saved(name TEXT PRIMARY KEY,query TEXT);
CREATE TABLE IF NOT EXISTS jobs(kind TEXT,target TEXT,model TEXT DEFAULT '',version INTEGER DEFAULT 1,status TEXT DEFAULT 'queued',
 priority INTEGER DEFAULT 0,attempts INTEGER DEFAULT 0,available INTEGER DEFAULT 0,error TEXT DEFAULT '',
 finished INTEGER DEFAULT 0,PRIMARY KEY(kind,target));
CREATE INDEX IF NOT EXISTS ready ON jobs(kind,status,priority DESC,available);
CREATE INDEX IF NOT EXISTS recent ON jobs(finished);
CREATE VIRTUAL TABLE IF NOT EXISTS geo USING rtree(id,minlat,maxlat,minlon,maxlon);
CREATE VIRTUAL TABLE IF NOT EXISTS search USING fts5(path,description,alt,note,tokenize='unicode61 remove_diacritics 2');
CREATE TRIGGER IF NOT EXISTS add_search AFTER INSERT ON files BEGIN
 INSERT INTO search(rowid,path,description,alt,note) VALUES(new.rowid,new.path,new.description,new.alt,(SELECT group_concat(text,' ') FROM notes WHERE asset=new.asset));
END;
CREATE TRIGGER IF NOT EXISTS edit_search AFTER UPDATE OF description,alt,asset ON files BEGIN
 UPDATE search SET description=new.description,alt=new.alt,note=(SELECT group_concat(text,' ') FROM notes WHERE asset=new.asset) WHERE rowid=new.rowid;
END;

CREATE TABLE IF NOT EXISTS faces(id INTEGER PRIMARY KEY,asset INTEGER,box TEXT,embedding TEXT,name TEXT DEFAULT '',confirmed INTEGER DEFAULT 0,model TEXT,UNIQUE(asset,box,model));
-- Invalidate the in-memory match list only when recognition inputs change.
CREATE TABLE IF NOT EXISTS face_revision(id INTEGER PRIMARY KEY CHECK(id=1),version INTEGER NOT NULL);
INSERT OR IGNORE INTO face_revision VALUES(1,0);
CREATE TRIGGER IF NOT EXISTS face_added AFTER INSERT ON faces BEGIN UPDATE face_revision SET version=version+1; END;
CREATE TRIGGER IF NOT EXISTS face_removed AFTER DELETE ON faces BEGIN UPDATE face_revision SET version=version+1; END;
CREATE TRIGGER IF NOT EXISTS face_changed AFTER UPDATE OF embedding,model,box,asset ON faces BEGIN UPDATE face_revision SET version=version+1; END;
CREATE INDEX IF NOT EXISTS faces_asset ON faces(asset);
CREATE INDEX IF NOT EXISTS people ON faces(name,asset);
CREATE TABLE IF NOT EXISTS hidden_people(name TEXT PRIMARY KEY);
CREATE INDEX IF NOT EXISTS unnamed_faces ON faces(id) WHERE name='';
CREATE TABLE IF NOT EXISTS vectors(asset INTEGER,model TEXT,embedding TEXT,PRIMARY KEY(asset,model));
CREATE INDEX IF NOT EXISTS preferred ON files(asset,active,public DESC);
CREATE INDEX IF NOT EXISTS by_category ON assets(category);
CREATE TRIGGER IF NOT EXISTS first_location AFTER INSERT ON files WHEN new.active=1 BEGIN
 UPDATE assets SET live=1 WHERE id=new.asset;
END;
CREATE TRIGGER IF NOT EXISTS move_location AFTER UPDATE OF active,asset ON files WHEN new.asset<>old.asset OR new.active<>old.active BEGIN
 UPDATE assets SET live=EXISTS(SELECT 1 FROM files WHERE asset=old.asset AND active=1) WHERE id=old.asset;
 UPDATE assets SET live=1 WHERE id=new.asset AND new.active=1;
END;
CREATE INDEX IF NOT EXISTS live_cameras ON assets(live,camera);
CREATE INDEX IF NOT EXISTS live_lenses ON assets(live,lens);
CREATE INDEX IF NOT EXISTS live_category ON assets(live,category);
CREATE INDEX IF NOT EXISTS live_year ON assets(live,substr(taken,1,4));
CREATE INDEX IF NOT EXISTS job_stats ON jobs(status,kind,finished);

-- Pre-v2 catalogues used filesystem modification times for missing EXIF.
-- Those timestamps are still in files.stamp for change detection.
BEGIN IMMEDIATE;
UPDATE assets SET taken=NULL,source=NULL WHERE source='mtime';
CREATE INDEX IF NOT EXISTS live_month ON assets(live,substr(taken,1,7),thumb);
PRAGMA user_version=2;
COMMIT;

-- Only the local terminal can approve a pending browser request.
CREATE TABLE IF NOT EXISTS browser_access(
 digest BLOB PRIMARY KEY, code TEXT UNIQUE, approved INTEGER NOT NULL DEFAULT 0, expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS browser_expiry ON browser_access(expires);

-- Place estimates never replace original EXIF coordinates or the GPS index.
CREATE TABLE IF NOT EXISTS place_names(
 location INTEGER PRIMARY KEY,place TEXT,cc TEXT,admin1 TEXT,admin2 TEXT,place_lat REAL,place_lon REAL);
CREATE INDEX IF NOT EXISTS by_place ON place_names(place);
CREATE VIRTUAL TABLE IF NOT EXISTS place_terms USING fts5(
 place,admin1,admin2,cc,tokenize='unicode61 remove_diacritics 2');
CREATE TABLE IF NOT EXISTS asset_places(
 asset INTEGER PRIMARY KEY,location INTEGER,place_source TEXT,observed TEXT,period TEXT);
CREATE INDEX IF NOT EXISTS place_photos ON asset_places(location,asset);
CREATE INDEX IF NOT EXISTS place_history ON asset_places(observed DESC,asset DESC) WHERE observed IS NOT NULL;
CREATE INDEX IF NOT EXISTS place_months ON asset_places(period,location);
CREATE TABLE IF NOT EXISTS place_summary(period TEXT,location INTEGER,screen INTEGER,n INTEGER,
 PRIMARY KEY(period,location,screen));

CREATE TABLE IF NOT EXISTS review(
 id TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(16)))),
 base TEXT NOT NULL, path TEXT NOT NULL, stamp TEXT NOT NULL,
 state TEXT NOT NULL, due INTEGER DEFAULT 0, target TEXT DEFAULT '',
 digest TEXT DEFAULT '', error TEXT DEFAULT '');
CREATE UNIQUE INDEX IF NOT EXISTS review_mark ON review(base,path,stamp) WHERE state IN ('green','red');
CREATE INDEX IF NOT EXISTS review_due ON review(state,due);
CREATE TABLE IF NOT EXISTS review_moves(id TEXT PRIMARY KEY,op TEXT,dest TEXT,digest TEXT);

CREATE TABLE IF NOT EXISTS videos(
 asset INTEGER PRIMARY KEY REFERENCES assets(id) ON DELETE CASCADE,
 duration REAL DEFAULT 0,codec TEXT DEFAULT '',audio TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS viewports(
 width INTEGER,height INTEGER,views INTEGER NOT NULL DEFAULT 0,last INTEGER,
 PRIMARY KEY(width,height));
CREATE TABLE IF NOT EXISTS view_recent(
 asset INTEGER PRIMARY KEY REFERENCES assets(id) ON DELETE CASCADE,last INTEGER);
CREATE INDEX IF NOT EXISTS viewed_at ON view_recent(last DESC);
