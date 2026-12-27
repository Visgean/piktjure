package gallery

import (
	"net/url"
	"strconv"
	"testing"
)

func TestAnyCamera(t *testing.T) {
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	var count int64
	for i, d := range []struct {
		make, model string
		camera      bool
	}{
		{"FUJIFILM", "X-T3", true}, {"SONY", "ILCE-7SM3", true}, {"RICOH IMAGING COMPANY, LTD.", "RICOH GR IIIx", true},
		{"Canon", "Canon EOS 80D", true}, {"NIKON CORPORATION", "NIKON D90", true}, {"Leica Camera AG", "LEICA CL", true},
		{"samsung", "NX300", true}, {"", "X-T5", true}, {"Panasonic", "DMC-GX80", true},
		{"Apple", "iPhone 14 Pro", false}, {"Apple", "iPad mini", false}, {"OnePlus", "HD1903", false},
		{"samsung", "SM-S901B", false}, {"Google", "Pixel 6", false}, {"SONY", "Xperia 1", false},
		{"Sony Ericsson", "U20i", false}, {"LGE", "Nexus 4", false}, {"", "", false}, {"Canon", "", false},
		{"NORITSU KOKI", "EZ Controller", false}, {"", "USB 2.0 PC Cam", false},
	} {
		id := i + 1
		must(t, g.write.exec("INSERT INTO assets(id,make,camera,taken) VALUES(?,?,?,'2024-06-01')", id, d.make, d.model))
		must(t, g.write.exec("INSERT INTO files(asset,path,active) VALUES(?,?,1)", id, strconv.Itoa(id)+".jpg"))
		rows, e := g.photos(url.Values{"camera": {"any"}, "make": {d.make}, "id": {strconv.Itoa(id)}})
		must(t, e)
		if (len(rows) == 1) != d.camera {
			t.Errorf("unexpected classification for %s %s", d.make, d.model)
		}
		if d.camera {
			count++
		}
	}
	periods, e := g.timeline(url.Values{"camera": {"any"}, "year": {"2024"}})
	must(t, e)
	if len(periods) != 1 || periods[0].num("n") != count {
		t.Fatal(periods)
	}
	rows, e := g.photos(url.Values{"camera": {"HD1903"}})
	must(t, e)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
}
