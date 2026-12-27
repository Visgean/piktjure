package gallery

import (
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Read the user's existing reverse_geocoder export in place. The augmented
// file from better_cities.ipynb includes smaller Czech municipalities.
func defaultGeoCitiesPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, name := range []string{
		"Dropbox/gits/experiments/use_where/cities_large.csv",
		"p/where/photos_where/cities.csv",
		"Dropbox/gits/experiments/use_where/cities.csv",
	} {
		path := filepath.Join(home, name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

type geoCity struct {
	Name, Admin1, Admin2, CC string
	Lat, Lon                 float64
	region                   string
}

func (c geoCity) Label() string {
	if c.region != "" && c.region != c.Name {
		return c.Name + ", " + c.region + ", " + c.CC
	}
	return c.Name + ", " + c.CC
}

// Keep each city in CSV order so exact ties are deterministic. The tree
// stores only integer indices and is immutable once loaded.
type geoCities struct {
	cities []geoCity
	tree   []int
}

func geoCoordinatesOK(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

func loadGeoCities(path string) (*geoCities, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	r := csv.NewReader(file)
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("cities CSV header: %w", err)
	}
	header[0] = strings.TrimPrefix(header[0], "\uFEFF")
	if !slices.Equal(header, []string{"lat", "lon", "name", "admin1", "admin2", "cc"}) {
		return nil, fmt.Errorf("expected cities CSV header lat,lon,name,admin1,admin2,cc")
	}
	db := &geoCities{}
	// Typical exports average 54 bytes per record. Reserve enough to avoid
	// reallocating the full catalogue repeatedly during startup.
	if info, err := file.Stat(); err == nil {
		db.cities = make([]geoCity, 0, min(info.Size()/48, 200000))
	}
	augmented := filepath.Base(path) == "cities_large.csv"
	for {
		fields, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		lat, errLat := strconv.ParseFloat(fields[0], 64)
		lon, errLon := strconv.ParseFloat(fields[1], 64)
		line, _ := r.FieldPos(0)
		if errLat != nil || errLon != nil || !geoCoordinatesOK(lat, lon) {
			return nil, fmt.Errorf("invalid city coordinates on line %d", line)
		}
		c := geoCity{Lat: lat, Lon: lon, Name: fields[2], Admin1: fields[3], Admin2: fields[4], CC: strings.ToUpper(fields[5])}
		// pandas lost the literal "NA" country code in cities_large.csv.
		// All 43 affected rows match Namibia records in the original cities.csv.
		if augmented && c.CC == "" && lat >= -29 && lat <= -17 && lon >= 11 && lon <= 25 {
			c.CC = "NA"
		}
		c.Name = cmp.Or(c.Name, c.Admin2, c.Admin1)
		if c.Name == "" || len(c.CC) != 2 {
			return nil, fmt.Errorf("missing city or country code on line %d", line)
		}
		db.cities = append(db.cities, c)
	}
	if len(db.cities) == 0 {
		return nil, fmt.Errorf("empty cities CSV")
	}
	db.buildIndex()
	return db, nil
}

func (db *geoCities) buildIndex() {
	db.tree = make([]int, len(db.cities))
	// Only lengthen the label when two places with this name would be
	// merged across regions by an exact place filter.
	first := make(map[[2]string]int, len(db.cities))
	for i, city := range db.cities {
		db.tree[i] = i
		key := [2]string{city.Name, city.CC}
		if j, ok := first[key]; !ok {
			first[key] = i
		} else if j >= 0 && db.cities[j].Admin1 != city.Admin1 {
			first[key] = -1
		}
	}
	for i, city := range db.cities {
		if first[[2]string{city.Name, city.CC}] < 0 {
			db.cities[i].region = city.Admin1
		}
	}
	db.partition(db.tree, true)
}

// A balanced 2D k-d tree, with the median at the center of each slice.
func (db *geoCities) partition(ids []int, byLat bool) {
	if len(ids) < 2 {
		return
	}
	slices.SortFunc(ids, func(i, j int) int {
		a, b := &db.cities[i], &db.cities[j]
		if byLat {
			return cmp.Compare(a.Lat, b.Lat)
		}
		return cmp.Compare(a.Lon, b.Lon)
	})
	m := len(ids) / 2
	db.partition(ids[:m], !byLat)
	db.partition(ids[m+1:], !byLat)
}

// Match photos_where's reverse_geocoder query on raw (latitude, longitude)
// degrees. This is a nearest settlement, not a political boundary test.
func (db *geoCities) nearest(lat, lon float64) (geoCity, bool) {
	if db == nil || len(db.tree) == 0 || !geoCoordinatesOK(lat, lon) {
		return geoCity{}, false
	}
	best, distance := -1, math.Inf(1)
	var visit func([]int, bool)
	visit = func(ids []int, byLat bool) {
		if len(ids) == 0 {
			return
		}
		m := len(ids) / 2
		id := ids[m]
		c := &db.cities[id]
		dy, dx := lat-c.Lat, lon-c.Lon
		d := dy*dy + dx*dx
		if d < distance || (d == distance && id < best) {
			best, distance = id, d
		}
		delta := dy
		if !byLat {
			delta = dx
		}
		near, far := ids[:m], ids[m+1:]
		if delta > 0 {
			near, far = far, near
		}
		visit(near, !byLat)
		if delta*delta <= distance {
			visit(far, !byLat)
		}
	}
	visit(db.tree, true)
	return db.cities[best], true
}
