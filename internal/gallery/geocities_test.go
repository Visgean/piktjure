package gallery

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

const geoHeader = "lat,lon,name,admin1,admin2,cc\n"

func TestGeoCityPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if path := defaultGeoCitiesPath(); path != "" {
		t.Fatal(path)
	}
	for _, name := range []string{"p/where/photos_where/cities.csv", "Dropbox/gits/experiments/use_where/cities_large.csv"} {
		path := filepath.Join(home, name)
		must(t, os.MkdirAll(filepath.Dir(path), 0700))
		must(t, os.WriteFile(path, []byte(geoHeader+
			"51,1,North,West,,AA\n51,2,North,West,,AA\n51,3,North,East,,AA\n"+
			"52,4,\"City, II\",State,,bb\n52,5,,Province,,AA\n-20,14,South,Region,,NA\n"), 0600))
		if selected := defaultGeoCitiesPath(); selected != path {
			t.Fatal(selected)
		}
		db, err := loadGeoCities(path)
		must(t, err)
		for _, test := range []struct {
			lat, lon float64
			expected string
		}{{51, 1.1, "North, West, AA"}, {51, 2, "North, West, AA"}, {51, 3, "North, East, AA"},
			{52, 4.1, "City, II, BB"}, {52, 5, "Province, AA"}, {-20, 14, "South, NA"}} {
			c, ok := db.nearest(test.lat, test.lon)
			if !ok || c.Label() != test.expected {
				t.Errorf("%+v => %v", test, c)
			}
		}
	}
}

func TestGeoCitiesValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cities_large.csv")
	for _, data := range []string{"", "a,b,c,d,e,f\n", geoHeader, geoHeader + "0,1,name\n", geoHeader + "NaN,0,A,,,CC\n", geoHeader + "1,181,B,,,CC\n", geoHeader + "0,0,C,,,\n"} {
		must(t, os.WriteFile(path, []byte(data), 0600))
		if _, err := loadGeoCities(path); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
	must(t, os.WriteFile(path, []byte(geoHeader+"-24,18,Town,Province,,\n"), 0600))
	db, err := loadGeoCities(path)
	must(t, err)
	if c, ok := db.nearest(-24, 18); !ok || c.CC != "NA" {
		t.Fatal(c)
	}
	if _, ok := db.nearest(math.NaN(), 0); ok {
		t.Fatal("NaN accepted")
	}
	if _, ok := db.nearest(0, -181); ok {
		t.Fatal("out of bounds longitude accepted")
	}
}

func TestGeoCitiesNearest(t *testing.T) {
	r := rand.New(rand.NewPCG(8, 21))
	db := &geoCities{cities: []geoCity{{Lat: 1, Lon: 2, Name: "First"}, {Lat: 1, Lon: 2, Name: "Duplicate"}}}
	for range 1000 {
		db.cities = append(db.cities, geoCity{Lat: r.Float64()*180 - 90, Lon: r.Float64()*360 - 180})
	}
	db.buildIndex()
	if c, _ := db.nearest(1, 2); c.Name != "First" {
		t.Fatal("unstable duplicate resolution", c)
	}
	for range 1000 {
		lat, lon := r.Float64()*180-90, r.Float64()*360-180
		var expected geoCity
		best := math.Inf(1)
		for _, c := range db.cities {
			d := (c.Lat-lat)*(c.Lat-lat) + (c.Lon-lon)*(c.Lon-lon)
			if d < best {
				best, expected = d, c
			}
		}
		if c, ok := db.nearest(lat, lon); !ok || c != expected {
			t.Fatalf("got %+v expected %+v", c, expected)
		}
	}
}
