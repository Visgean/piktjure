package gallery

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestRiverSharedPool(t *testing.T) {
	g, e := Open(fixture(t))
	must(t, e)
	defer g.Close()
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan string, 32)
	release := make(chan struct{}, 1)
	defer close(release)
	defer cancel()
	g.scheduler.process = func(_ context.Context, kind, id string) (update, error) {
		started <- kind
		<-release
		return nil, nil
	}
	for i := range 20 {
		must(t, enqueue(g.write.c, "thumb", i, 0))
	}
	must(t, g.startRiver(ctx))
	next := func(want string) {
		t.Helper()
		select {
		case got := <-started:
			if got != want {
				t.Fatalf("started %s, expected %s", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("no %s started", want)
		}
	}
	for range 10 {
		next("thumb")
	}
	must(t, g.requestImage(ctx, "preview", 101))
	must(t, g.requestImage(ctx, "thumb", 102))
	must(t, g.dispatch(ctx))
	select {
	case kind := <-started:
		t.Fatalf("exceeded shared limit with %s", kind)
	case <-time.After(100 * time.Millisecond):
	}
	release <- struct{}{}
	next("preview")
	release <- struct{}{}
	next("thumb")
	r, e := g.read.query("SELECT target FROM jobs WHERE target='102' AND status='running'")
	must(t, e)
	if len(r) != 1 {
		t.Fatal("visible thumbnail did not jump the backlog")
	}
}

func TestRiverMigration(t *testing.T) {
	cfg := fixture(t)
	d, e := connect(filepath.Join(cfg.Data, "catalogue.sqlite"))
	must(t, e)
	must(t, d.c.script(schema))
	must(t, d.exec("INSERT INTO jobs(kind,target,status) VALUES('hash','1','running'),('hash','2','queued'),('hash','3','queued'),('thumb','4','done'),('thumb','5','failed'),('thumb','6','queued')"))
	d.close()
	g, e := Open(cfg)
	must(t, e)
	ctx := context.Background()
	must(t, g.dispatch(ctx))
	must(t, g.dispatch(ctx))
	rows, e := g.read.query("SELECT id FROM river_job")
	must(t, e)
	if len(rows) != 3 {
		t.Fatalf("expected two hashes and a thumbnail, got %v", rows)
	}
	must(t, g.requestImage(ctx, "thumb", 6))
	must(t, g.dispatch(ctx))
	g.Close()
	g, e = Open(cfg)
	must(t, e)
	defer g.Close()
	must(t, g.dispatch(ctx))
	rows, e = g.read.query("SELECT j.status,r.priority FROM jobs j LEFT JOIN river_job r ON r.id=j.river_id ORDER BY j.target")
	must(t, e)
	if len(rows) != 6 || rows[0].str("status") != "queued" || rows[3].str("status") != "done" || rows[4].str("status") != "failed" || rows[5].num("priority") != 2 {
		t.Fatal(rows)
	}
	rows, e = g.read.query("SELECT state FROM river_job WHERE state='available'")
	must(t, e)
	if len(rows) != 3 {
		t.Fatal(rows)
	}
}
