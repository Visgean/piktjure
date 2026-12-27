package gallery

import (
	"os"
	"testing"
	"time"
)

func TestLibrary(t *testing.T) {
	p := os.Getenv("PIKTJURE_TEST_ROOT")
	if p == "" {
		t.Skip("set PIKTJURE_TEST_ROOT for read-only scan")
	}
	g, e := Open(Config{Root: p, Data: t.TempDir(), Cache: t.TempDir()})
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	for i := 0; i < 2; i++ {
		s := time.Now()
		if e = g.Scan(); e != nil {
			t.Fatal(e)
		}
		t.Log("scan", time.Since(s))
	}
	r, e := g.read.query("SELECT count(*) n,sum(public) published FROM files")
	t.Log(r, e)
	for _, k := range []string{"album", "metadata", "hash", "thumb", "category", "preview"} {
		if k == "preview" {
			if e = enqueue(g.write.c, k, 1, 1); e != nil {
				t.Fatal(e)
			}
		}
		n := 12
		if k == "album" {
			n = 2000
		}
		for range n {
			worked, e := sampleJob(g, k)
			if e != nil {
				t.Fatal(e)
			}
			if !worked {
				break
			}
		}
	}
	r, e = g.read.query("SELECT kind,status,count(*) n,error FROM jobs GROUP BY kind,status")
	t.Log(r, e)
	for _, x := range r {
		if x.str("error") != "" {
			t.Error(x)
		}
	}
}
