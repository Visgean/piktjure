package gallery

import (
	"context"
	"testing"
	"time"
)

func TestActiveAndIdleWorkers(t *testing.T) {
	for _, idle := range []int{0, 1} {
		cfg := fixture(t)
		cfg.IdleWorkers = idle
		cfg.Workers = 12
		cfg.IdleAfter = time.Minute
		g, e := Open(cfg)
		must(t, e)
		defer g.Close()
		g.touch()
		for i := range 18 {
			must(t, enqueue(g.write.c, "preview", i, 0))
		}
		if g.enterIdle(time.Now()) || !g.enterIdle(time.Now().Add(2*time.Minute)) {
			t.Fatal("bad timeout")
		}
		h := g.routes(nil)
		request(t, h, "index/status")
		if g.workerLimit() != idle {
			t.Fatal("status polling woke workers")
		}
		check := func(expected int64) {
			t.Helper()
			must(t, g.dispatch(context.Background()))
			rows, e := g.read.query("SELECT count(*) n FROM jobs WHERE river_id IS NOT NULL")
			must(t, e)
			if rows[0].num("n") != expected {
				t.Fatalf("expected %d, got %v", expected, rows)
			}
		}
		check(int64(idle))
		check(int64(idle))
		request(t, h, "activity", "")
		if g.activity.idle.Load() || g.workerLimit() != 12 {
			t.Fatal("activity did not restore workers")
		}
		check(10)
		if !g.enterIdle(time.Now().Add(2 * time.Minute)) {
			t.Fatal("did not return to idle")
		}
		request(t, h, "photos")
		if g.activity.idle.Load() {
			t.Fatal("gallery request did not wake workers")
		}
	}
}

func TestIdleMonitor(t *testing.T) {
	cfg := fixture(t)
	cfg.IdleAfter = 50 * time.Millisecond
	g, e := Open(cfg)
	must(t, e)
	defer g.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g.touch()
	g.wg.Go(func() { g.monitorActivity(ctx) })
	deadline := time.Now().Add(3 * time.Second)
	for !g.activity.idle.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !g.activity.idle.Load() {
		t.Fatal("idle monitor failed")
	}
	g.touch()
	if g.activity.idle.Load() {
		t.Fatal("failed to wake")
	}
}
