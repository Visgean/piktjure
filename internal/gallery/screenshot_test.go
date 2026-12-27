package gallery

import (
	"net/url"
	"path/filepath"
	"testing"
)

func TestEmbeddedScreenshot(t *testing.T) {
	for _, v := range []string{"Screenshot", "ASCII\x00\x00\x00Screenshot", "screenshot\x00"} {
		if !screenshotComment(v) {
			t.Fatal(v)
		}
	}
	cfg := fixture(t)
	d, e := connect(filepath.Join(cfg.Data, "catalogue.sqlite"))
	must(t, e)
	must(t, d.c.script(schema))
	must(t, d.c.script(`ALTER TABLE assets ADD COLUMN screenshot INTEGER NOT NULL DEFAULT 0;
 INSERT INTO assets(id,exif,screenshot) VALUES
 (1,'{"UserComment":"ASCII\u0000\u0000\u0000Screenshot"}',0),
 (2,'{"UserComment":"Example of a screenshot"}',0),
 (3,'{"ImageDescription":"Screenshot"}',0),
 (4,'{}',1);
 INSERT INTO files(asset,path,active) VALUES(1,'IMG_0001.png',1),(2,'2.jpg',1),(3,'3.png',1),(4,'Screenshot 1.png',1);`))
	d.close()
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	check := func() {
		t.Helper()
		rows, e := g.photos(url.Values{"screenshot": {"1"}})
		must(t, e)
		if len(rows) != 2 || rows[0].num("id") != 4 || rows[1].num("id") != 1 {
			t.Fatal(rows)
		}
	}
	check()
	must(t, g.write.tx(func(c conn) error { return refreshNames(c, 1) }))
	check()
}
