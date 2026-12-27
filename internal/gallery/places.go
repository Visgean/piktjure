package gallery

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"
)

const placeJoin = " LEFT JOIN asset_places ap ON ap.asset=a.id LEFT JOIN place_names pn ON pn.location=ap.location "
const placeFields = "pn.place,pn.cc,pn.admin1,pn.admin2,pn.place_lat,pn.place_lon,ap.place_source"

// A change to a single GPS observation can affect many subsequent days.
// Coalesce changes into one durable job. A superseded delivery cannot publish
// stale results because River checks the job version before applying an update.
func (g *Gallery) setupPlaces() error {
	if g.Cities == "auto" {
		g.Cities = defaultGeoCitiesPath()
	}
	if g.Cities == "" {
		return nil
	}
	info, e := os.Stat(g.Cities)
	if e != nil {
		return e
	}
	return g.write.tx(func(c conn) error {
		if err := c.exec(`INSERT INTO jobs(kind,target,model) VALUES('places','library',?)
   ON CONFLICT(kind,target) DO UPDATE SET model=excluded.model,status='queued',
   available=0,attempts=0,error='',finished=0,version=version+1 WHERE model<>excluded.model`,
			"cities-v2:"+g.Cities+stamp(info)+":"+g.IgnoreCountries); err != nil {
			return err
		}
		return c.exec(`CREATE TRIGGER IF NOT EXISTS places_changed AFTER UPDATE OF live,taken,lat,lon,screenshot ON assets
   WHEN (new.live<>old.live OR new.taken IS NOT old.taken OR new.lat IS NOT old.lat OR new.lon IS NOT old.lon OR new.screenshot<>old.screenshot)
    AND (old.taken IS NOT NULL OR new.taken IS NOT NULL OR old.lat IS NOT NULL OR new.lat IS NOT NULL)
   BEGIN
    UPDATE jobs SET status='queued',available=unixepoch()+3,attempts=0,error='',finished=0,version=version+1
    WHERE kind='places' AND target='library' AND (status<>'queued' OR river_id IS NOT NULL OR available<unixepoch()+3);
   END`)
	})
}

// A day belongs to its final observed city, as in Where's inclusive country
// intervals. Carry it forward until the next observation. GPS always wins on
// the individual photograph, including on travel days and undated originals.
func (g *Gallery) indexPlaces(ctx context.Context) (update, error) {
	cities, err := loadGeoCities(g.Cities)
	if err != nil {
		return nil, err
	}
	photos, err := g.read.query(`SELECT id,taken,lat,lon FROM assets WHERE live=1 AND
   (taken IS NOT NULL OR (lat IS NOT NULL AND lon IS NOT NULL)) ORDER BY taken,id`)
	if err != nil {
		return nil, err
	}
	ignore := map[string]bool{}
	for _, cc := range strings.Split(g.IgnoreCountries, ",") {
		ignore[strings.ToUpper(strings.TrimSpace(cc))] = true
	}
	ids := make(map[geoCity]int)
	var names [][]any
	var assignments [][]any
	today := time.Now().Format("2006-01-02")
	last := 0
	for start := 0; start < len(photos); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		day := photos[start].str("taken")
		day = day[:min(10, len(day))]
		end := start + 1
		for end < len(photos) {
			next := photos[end].str("taken")
			if next[:min(10, len(next))] != day {
				break
			}
			end++
		}
		dated := len(day) == 10
		var period any
		if dated {
			period = day[:7]
		}
		for _, p := range photos[start:end] {
			lat, ok := p["lat"].(float64)
			lon, valid := p["lon"].(float64)
			if !ok || !valid {
				continue
			}
			city, ok := cities.nearest(lat, lon)
			if !ok {
				continue
			}
			location := ids[city]
			if location == 0 {
				location = len(names) + 1
				ids[city] = location
				names = append(names, []any{city.Label(), city.CC, city.Admin1, city.Admin2, city.Lat, city.Lon})
			}
			var observation any
			if dated && !ignore[city.CC] {
				last = location
				observation = p["taken"]
			}
			assignments = append(assignments, []any{p["id"], location, "gps", observation, period})
		}
		if dated && last != 0 && day <= today {
			for _, p := range photos[start:end] {
				if p["lat"] == nil || p["lon"] == nil {
					assignments = append(assignments, []any{p["id"], last, "inferred", nil, period})
				}
			}
		}
		start = end
	}
	// Build batches outside the write transaction. Readers see either the old
	// snapshot or the complete new one, never a partially rebuilt travel history.
	citiesJSON, err := json.Marshal(names)
	if err != nil {
		return nil, err
	}
	linksJSON, err := json.Marshal(assignments)
	if err != nil {
		return nil, err
	}
	return func(c conn) error {
		for _, table := range []string{"asset_places", "place_names", "place_terms", "place_summary"} {
			if e := c.exec("DELETE FROM " + table); e != nil {
				return e
			}
		}
		if len(names) == 0 {
			return nil
		}
		if e := c.exec(`INSERT INTO place_names SELECT key+1,value->>0,value->>1,value->>2,value->>3,value->>4,value->>5 FROM json_each(?)`, string(citiesJSON)); e != nil {
			return e
		}
		if e := c.exec(`INSERT INTO place_terms(rowid,place,admin1,admin2,cc) SELECT location,place,admin1,admin2,cc FROM place_names`); e != nil {
			return e
		}
		if e := c.exec(`INSERT INTO asset_places SELECT value->>0,value->>1,value->>2,value->>3,value->>4 FROM json_each(?)`, string(linksJSON)); e != nil {
			return e
		}
		return c.exec(`INSERT INTO place_summary
   SELECT ap.period,ap.location,a.screenshot,count(*) FROM asset_places ap
   JOIN assets a ON a.id=ap.asset WHERE ap.period IS NOT NULL GROUP BY ap.period,ap.location,a.screenshot`)
	}, nil
}

// The sorted observations are a compact day calendar, including days when
// no photograph was taken. Do not extrapolate into the future.
func (g *Gallery) placeDay(day string) (row, error) {
	date, err := time.Parse("2006-01-02", day)
	if err != nil {
		return nil, err
	}
	result := row{"day": day}
	if day > time.Now().Format("2006-01-02") {
		return result, nil
	}
	rows, err := g.read.query(`SELECT place,cc,admin1,admin2,place_lat,place_lon,observed
 FROM asset_places ap JOIN place_names pn USING(location)
 WHERE observed<? ORDER BY observed DESC,asset DESC LIMIT 1`, date.AddDate(0, 0, 1).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		result = rows[0]
		result["day"] = day
		result["place_source"] = conditional(len(result.str("observed")) >= 10 && result.str("observed")[:10] == day, "gps", "inferred")
	}
	return result, nil
}

// Rank only matching photos. A filtered roll must not expose unrelated places
// from other photos taken during that month.
func (g *Gallery) monthPlaces(periods []row, f filter, count string) error {
	const all = " FROM assets a WHERE live=1"
	var totals string
	switch f.sql {
	case all:
		totals = "SELECT period,location,sum(n) n FROM place_summary GROUP BY period,location"
	case all + " AND a.screenshot=?":
		totals = "SELECT period,location,n FROM place_summary WHERE screen=?"
	default:
		f.sql = strings.Replace(f.sql, " FROM assets a ", " FROM assets a JOIN asset_places ap ON ap.asset=a.id ", 1)
		totals = "SELECT ap.period,ap.location," + count + " n" + f.sql + " AND ap.period IS NOT NULL GROUP BY ap.period,ap.location"
	}
	labels, e := g.read.query(`WITH totals AS (`+totals+`
 ), ranked AS (
   SELECT period,place,row_number() OVER(PARTITION BY period ORDER BY n DESC,place) position
   FROM totals JOIN place_names USING(location)
 ) SELECT period,place FROM ranked WHERE position<=3 ORDER BY period,position`, f.args...)
	if e != nil {
		return e
	}
	byMonth := map[string][]string{}
	for _, r := range labels {
		m := r.str("period")
		byMonth[m] = append(byMonth[m], r.str("place"))
	}
	for _, r := range periods {
		if names := byMonth[r.str("period")]; len(names) > 0 {
			r["places"] = names
		}
	}
	return nil
}
