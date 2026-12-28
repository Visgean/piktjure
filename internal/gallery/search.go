package gallery

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type filter struct {
	sql  string
	args []any
}

func (f *filter) add(clause string, args ...any) {
	f.sql += " AND " + clause
	f.args = append(f.args, args...)
}
func values(v any) []any {
	if v == nil {
		return nil
	}
	if a := list(v); a != nil {
		return a
	}
	return []any{v}
}
func (g *Gallery) filter(q url.Values) (filter, error) {
	return g.buildFilter(q, false)
}

// A live asset already represents all its active copies. Only queries with
// file-level criteria need a join and a distinct count for summaries.
func assetSummary(q url.Values) bool {
	return !q.Has("folder") && !q.Has("public") && !q.Has("q")
}
func (g *Gallery) buildFilter(q url.Values, assetsOnly bool) (filter, error) {
	f := filter{sql: " FROM assets a JOIN files f ON f.asset=a.id WHERE f.active=1"}
	if assetsOnly {
		f.sql = " FROM assets a WHERE live=1"
	}
	if q.Has("folder") {
		p := q.Get("folder")
		rows, e := g.read.query("SELECT meta FROM albums WHERE active=1 AND path=?", p)
		if e != nil {
			return f, e
		}
		var m row
		if len(rows) > 0 {
			_ = json.Unmarshal([]byte(rows[0].str("meta")), &m)
		}
		collect := asRow(m["collect"])
		if len(collect) == 0 {
			f.add("f.folder=?", p)
		} else {
			f.add("f.public=1 AND NOT EXISTS(SELECT 1 FROM albums s WHERE s.secret=1 AND s.active=1 AND (s.path=f.folder OR substr(f.folder,1,length(s.path)+1)=s.path||'/'))")
			for key, col := range map[string]string{"model": "camera", "lens": "lens", "photos": "path"} {
				parts := []string{}
				for _, v := range values(collect[key]) {
					switch col {
					case "lens":
						parts = append(parts, "instr(lower(lens),lower(?))>0")
					case "path":
						parts = append(parts, "f.path=?")
						v = "public/" + strings.TrimPrefix(fmt.Sprint(v), "/")
					default:
						parts = append(parts, "camera=? COLLATE NOCASE")
					}
					f.args = append(f.args, v)
				}
				if len(parts) > 0 {
					f.add("(" + strings.Join(parts, " OR ") + ")")
				}
			}
		}
	}
	if q.Get("media") == "video" {
		f.add("a.id IN (SELECT asset FROM videos)")
	}
	if q.Has("screenshot") {
		f.add("a.screenshot=?", flag(q.Get("screenshot") == "1" || q.Get("screenshot") == "true"))
	}
	if q.Has("public") {
		f.add("f.public=?", flag(q.Get("public") == "true" || q.Get("public") == "1"))
	}
	if period := q.Get("period"); period != "" {
		if period == "undated" {
			f.add("taken IS NULL")
		} else {
			month, err := time.Parse("2006-01", period)
			if err != nil {
				return f, fmt.Errorf("expected period YYYY-MM or undated")
			}
			f.add("taken>=? AND taken<?", period, month.AddDate(0, 1, 0).Format("2006-01"))
		}
	}
	if q.Has("gps") {
		if q.Get("gps") == "1" {
			f.add("lat IS NOT NULL AND lon IS NOT NULL")
		} else {
			f.add("(lat IS NULL OR lon IS NULL)")
		}
	}
	for key, col := range map[string]string{"year": "substr(taken,1,4)", "month": "substr(taken,6,2)", "camera": "camera", "make": "make", "category": "category", "id": "a.id", "lens": "lens", "iso": "iso", "shutter": "shutter", "focal": "focal", "aperture": "aperture", "from": "taken", "to": "substr(taken,1,10)", "minIso": "iso", "maxIso": "iso", "minFocal": "focal", "maxFocal": "focal", "minAperture": "aperture", "maxAperture": "aperture"} {
		if v := q.Get(key); v != "" {
			if key == "camera" && v == "any" {
				f.add(dedicatedCamera)
				continue
			}
			op := "="
			if strings.HasPrefix(key, "min") || key == "from" {
				op = ">="
			}
			if strings.HasPrefix(key, "max") || key == "to" {
				op = "<="
			}
			if key == "lens" {
				f.add("instr(lower(lens),lower(?))>0", v)
			} else {
				f.add(col+op+"?", v)
			}
		}
	}
	if place := q.Get("place"); place != "" {
		f.add("a.id IN (SELECT asset FROM asset_places JOIN place_names USING(location) WHERE place=?)", place)
	}
	if cc := q.Get("country"); cc != "" {
		f.add("a.id IN (SELECT asset FROM asset_places JOIN place_names USING(location) WHERE cc=?)", strings.ToUpper(cc))
	}
	if q.Has("face") {
		id, err := strconv.ParseInt(q.Get("face"), 10, 64)
		if err != nil || id < 1 {
			return f, fmt.Errorf("invalid face id")
		}
		ids, err := g.matchingAssets(id)
		if err != nil {
			return f, err
		}
		f.add("a.id IN (SELECT value FROM json_each(?))", ids)
	}
	if v := q.Get("person"); v != "" {
		f.add("a.id IN (SELECT asset FROM faces WHERE name=?)", conditional(v == "__unknown", "", v))
	}
	if v := strings.Fields(q.Get("q")); len(v) > 0 {
		for i, w := range v {
			v[i] = "\"" + strings.ReplaceAll(w, "\"", "\"\"") + "\"*"
		}
		match := strings.Join(v, " AND ")
		f.add(`f.rowid IN (SELECT rowid FROM search WHERE search MATCH ?
   UNION ALL SELECT rowid FROM files WHERE asset IN (
    SELECT asset FROM asset_places WHERE location IN (SELECT rowid FROM place_terms WHERE place_terms MATCH ?)))`, match, match)
	}
	if b := q.Get("bbox"); b != "" {
		parts := strings.Split(b, ",")
		if len(parts) != 4 {
			return f, fmt.Errorf("expected west,south,east,north")
		}
		var bounds []any
		for _, p := range parts {
			x, e := strconv.ParseFloat(p, 64)
			if e != nil || math.IsNaN(x) || math.IsInf(x, 0) {
				return f, fmt.Errorf("invalid bounds")
			}
			bounds = append(bounds, x)
		}
		f.add(`a.id IN (SELECT id FROM geo WHERE maxlon>=? AND maxlat>=? AND minlon<=? AND minlat<=?
   UNION ALL SELECT asset FROM asset_places JOIN place_names USING(location)
   WHERE place_source='inferred' AND place_lon>=? AND place_lat>=? AND place_lon<=? AND place_lat<=?)`, append(bounds, bounds...)...)
	}
	return f, nil
}
func intParam(q url.Values, key string, def, low, high int) int {
	n, e := strconv.Atoi(q.Get(key))
	if e != nil {
		return def
	}
	return max(low, min(high, n))
}

const videoFields = "(SELECT duration FROM videos WHERE asset=a.id) duration,(SELECT codec FROM videos WHERE asset=a.id) codec"
const fields = "a.id,a.hash," + videoFields + ",taken,source,camera,lens,make,iso,focal,aperture,shutter,width,height,lat,lon,category,screenshot,thumb,preview,f.path,f.folder,f.size,f.public,f.description,f.alt"

func (g *Gallery) photos(q url.Values) ([]row, error) {
	return g.photoRows(q, fields)
}
func (g *Gallery) photoRows(q url.Values, columns string) ([]row, error) {
	around := q.Has("around") && columns == "a.id"
	assetsOnly := around && assetSummary(q)
	f, e := g.buildFilter(q, assetsOnly)
	if e != nil {
		return nil, e
	}
	if columns == fields {
		f.sql = strings.Replace(f.sql, " FROM assets a ", " FROM assets a "+placeJoin, 1)
		columns += "," + placeFields
	}
	order := "taken DESC,a.id DESC"
	if q.Has("folder") {
		span, e := g.read.query("SELECT julianday(max(taken))-julianday(min(taken))>=11 rev"+f.sql, f.args...)
		if e != nil {
			return nil, e
		}
		if span[0].num("rev") == 0 {
			order = "taken ASC NULLS LAST,f.path"
		}
		order = "f.pos>0 DESC,f.pos," + order
	} else if !q.Has("q") && !assetsOnly {
		scope := ""
		if q.Has("public") {
			scope = " AND f2.public=f.public"
		}
		f.add("f.rowid=(SELECT f2.rowid FROM files f2 WHERE f2.asset=a.id AND f2.active=1" + scope + " ORDER BY f2.public DESC LIMIT 1)")
	} else if !assetsOnly {
		// Prefer a public path if both copies match. Do not lose private-only search hits.
		f.sql += " GROUP BY a.id"
	}
	if q.Get("sort") == "oldest" {
		order = "taken ASC NULLS LAST,a.id"
	}
	if around {
		merged, _, err := g.feedFilter(q, f)
		if err != nil {
			return nil, err
		}
		return g.neighbors(q, merged, order)
	}
	published := "f.public"
	if !q.Has("folder") && q.Has("q") {
		published = "max(f.public)"
	}
	return g.read.query("SELECT "+columns+","+published+" published"+f.sql+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(f.args, intParam(q, "limit", 120, 1, 500), intParam(q, "offset", 0, 0, 10000000))...)
}
func conditional(b bool, a, c string) string {
	if b {
		return a
	}
	return c
}
func (g *Gallery) facets(q url.Values) (row, error) {
	f, e := g.buildFilter(q, assetSummary(q))
	if e != nil {
		return nil, e
	}
	result := row{}
	if len(q) == 0 {
		f.sql = " FROM assets a WHERE live=1"
	}
	for key, col := range map[string]string{"camera": "camera", "year": "substr(taken,1,4)", "lens": "lens", "category": "category", "total": "'all'"} {
		n := "count(DISTINCT a.id)"
		if assetSummary(q) || q.Has("folder") {
			n = "count(*)"
		}
		if key == "total" && len(q) == 0 {
			n = "count(*)"
			rows, e := g.read.query("SELECT 'all' value,count(*) n FROM assets WHERE live=1")
			if e != nil {
				return nil, e
			}
			result[key] = rows
			continue
		}
		rows, e := g.read.query("SELECT "+col+" value,"+n+" n"+f.sql+" GROUP BY 1 ORDER BY "+conditional(key == "year", "value DESC", "n DESC"), f.args...)
		if e != nil {
			return nil, e
		}
		result[key] = rows
	}
	return result, nil
}
func (g *Gallery) clusters(q url.Values) ([]row, error) {
	f, e := g.filter(q)
	if e != nil {
		return nil, e
	}
	step := 360 / math.Exp2(float64(intParam(q, "zoom", 2, 0, 22))+2)
	f.sql = strings.Replace(f.sql, " FROM assets a ", " FROM assets a "+placeJoin, 1)
	return g.read.query(`SELECT avg(lat) lat,avg(lon) lon,count(*) n,min(id) id,min(lat) south,max(lat) north,min(lon) west,max(lon) east,sum(estimated) inferred FROM (
  SELECT DISTINCT a.id,coalesce(a.lat,pn.place_lat) lat,coalesce(a.lon,pn.place_lon) lon,
  CASE WHEN ap.place_source='inferred' THEN 1 ELSE 0 END estimated`+f.sql+`
  AND (a.lat IS NOT NULL AND a.lon IS NOT NULL OR ap.place_source='inferred'))
  GROUP BY cast((lat+90)/? AS INT),cast((lon+180)/? AS INT)`, append(f.args, step, step)...)
}
func (g *Gallery) albums() ([]row, error) {
	rows, e := g.read.query("SELECT path,parent,secret,info,meta FROM albums WHERE active=1")
	if e != nil {
		return nil, e
	}
	index := map[string]row{}
	for _, r := range rows {
		var m row
		_ = json.Unmarshal([]byte(r.str("meta")), &m)
		r["meta"] = m
		index[r.str("path")] = r
		r["count"] = int64(0)
	}
	pictures, e := g.read.query("WITH candidates AS (  SELECT f.folder,a.id,max(a.taken) OVER (PARTITION BY f.folder) taken,  count(*) OVER (PARTITION BY f.folder) n,  row_number() OVER (PARTITION BY f.folder ORDER BY CASE  WHEN f.path=(CASE WHEN f.folder='' THEN '' ELSE f.folder||'/' END)||json_extract(b.meta,'$.cover') THEN -2  WHEN lower(f.path) GLOB (CASE WHEN f.folder='' THEN '' ELSE lower(f.folder)||'/' END)||'main.*' THEN -1  ELSE coalesce(abs(a.width*1.0/a.height-1.77778),100) END,f.path) rn  FROM files f JOIN assets a ON a.id=f.asset JOIN albums b ON b.path=f.folder WHERE f.active=1)  SELECT folder,id,taken,n FROM candidates WHERE rn=1")
	if e != nil {
		return nil, e
	}
	scores := map[string]float64{}
	for _, p := range pictures {
		dir := p.str("folder")
		for {
			r := index[dir]
			if r == nil {
				break
			}
			r["count"] = r.num("count") + p.num("n")
			if p.str("taken") > r.str("latest") {
				r["latest"] = p["taken"]
			}
			s := 100.0
			if dir == p.str("folder") {
				s = 0
			}
			if r["cover"] == nil || s < scores[dir] {
				scores[dir] = s
				r["cover"] = p["id"]
			}
			if dir == "" {
				break
			}
			dir = folder(dir)
		}
	}
	return rows, nil
}

// timeline returns section sizes for the virtual grid. Count matching assets,
// even if multiple paths match. A generated thumbnail makes the best cover.
func (g *Gallery) timeline(q url.Values) ([]row, error) {
	f, e := g.buildFilter(q, assetSummary(q))
	if e != nil {
		return nil, e
	}
	count := "count(DISTINCT a.id)"
	if assetSummary(q) || q.Has("folder") {
		count = "count(*)"
	}
	direction := "DESC"
	if q.Get("sort") == "oldest" {
		direction = "ASC"
	}
	merged, _, err := g.feedFilter(q, f)
	if err != nil {
		return nil, err
	}
	periods, e := g.read.query("SELECT substr(taken,1,7) period,"+count+" n,coalesce(min(a.id) FILTER(WHERE thumb=1),min(a.id)) cover"+merged.sql+" GROUP BY 1 ORDER BY 1 "+direction+" NULLS LAST", merged.args...)
	if e != nil || len(periods) == 0 {
		return periods, e
	}
	return periods, g.monthPlaces(periods, f, count)
}

// A grid click includes a provisional index. Validate it against the current
// filtered order before using it. Direct links and changed libraries use rank.
func (g *Gallery) neighbors(q url.Values, f filter, order string) ([]row, error) {
	id, err := strconv.ParseInt(q.Get("around"), 10, 64)
	if err != nil || id == 0 || id < 0 && q.Get("inbox") != "1" {
		return nil, fmt.Errorf("invalid photo id")
	}
	if i := intParam(q, "offset", -1, 0, 10000000); i >= 0 {
		start := max(0, i-3)
		rows, e := g.read.query("SELECT a.id"+f.sql+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(f.args, i-start+4, start)...)
		if e != nil {
			return nil, e
		}
		if i-start < len(rows) && rows[i-start].num("id") == id {
			for j, r := range rows {
				r["idx"] = start + j
			}
			return rows, nil
		}
	}
	return g.read.query(`WITH ordered AS MATERIALIZED (
  SELECT a.id,row_number() OVER (ORDER BY `+order+`)-1 idx`+f.sql+`
 ), focus AS (SELECT min(idx) pos FROM ordered WHERE id=?)
 SELECT id,idx FROM ordered,focus WHERE idx BETWEEN pos-3 AND pos+3 ORDER BY idx`, append(f.args, id)...)
}
