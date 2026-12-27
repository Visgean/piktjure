package gallery

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestFilenameDate(t *testing.T) {
	for path, want := range map[string]string{
		"2020-02-29 12.35.09-1.jpg":                "2020-02-29T12:35:09",
		"Screenshot 2024-01-02 at 11.59.04 PM.png": "2024-01-02T23:59:04",
		"Screenshot from 2024-02-10 15-00-05.png":  "2024-02-10T15:00:05",
		"IMG_20220704_081234_HDR.jpg":              "2022-07-04T08:12:34",
		"20210216011040_1.jpg":                     "2021-02-16T01:10:40",
		"2023.08.02 - 22.00.33.04.jpg":             "2023-08-02T22:00:33",
		"IMG-20210513-WA0003.jpg":                  "2021-05-13",
		"2022-02-29.jpg":                           "", "2025-01-01/DSCF1234.jpg": "", "123456_202012123456789_44444_n.jpg": "",
		"20230201-20230302.jpg": "", "Screenshot 2025-02-01 at 1.22.33 PM.png": "2025-02-01T13:22:33",
		"DSC20240102.jpg": "", "2023-01-01 to 2024-01-01.jpg": "",
	} {
		if got := filenameDate(path); got != want {
			t.Errorf("%s: got %q want %q", path, got, want)
		}
	}
}

func TestNameMigration(t *testing.T) {
	cfg := fixture(t)
	d, e := connect(filepath.Join(cfg.Data, "catalogue.sqlite"))
	must(t, e)
	must(t, d.c.script(schema))
	must(t, d.c.script(`
 INSERT INTO assets(id,taken,source) VALUES(1,NULL,NULL),(2,'2010-01-01','DateTimeOriginal'),(3,NULL,NULL);
 INSERT INTO files(asset,path,active) VALUES(1,'Screenshot 2024-04-04 at 12.05.01.png',1),
 (2,'Game screenshots/example/2023-01-02.jpg',1),(3,'2021-02-02.jpg',1),(3,'2021-02-03.jpg',1);`))
	d.close()
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	items, e := g.photos(url.Values{"screenshot": {"1"}})
	must(t, e)
	if len(items) != 2 || items[0].str("source") != "filename" || items[1].str("taken") != "2010-01-01" {
		t.Fatal(items)
	}
	periods, e := g.timeline(url.Values{"screenshot": {"0"}})
	must(t, e)
	if len(periods) != 1 || periods[0]["period"] != nil {
		t.Fatal(periods)
	}
}

func TestNameAfterMove(t *testing.T) {
	cfg := fixture(t)
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	p := filepath.Join(cfg.Root, "public", "a.jpg")
	renamed := filepath.Join(cfg.Root, "Screenshot_20221011-091211.jpg")
	must(t, os.Rename(p, renamed))
	must(t, g.Scan())
	drain(t, g, "metadata", "category", "hash")
	items, e := g.photos(url.Values{"screenshot": {"1"}, "year": {"2022"}, "category": {"landscape"}})
	must(t, e)
	if len(items) != 1 || items[0].str("taken") != "2022-10-11T09:12:11" {
		t.Fatal(items)
	}
	must(t, os.Rename(renamed, p))
	must(t, g.Scan())
	items, e = g.photos(url.Values{"screenshot": {"0"}, "period": {"undated"}})
	must(t, e)
	if len(items) != 1 || items[0]["source"] != nil {
		t.Fatal(items)
	}
}
