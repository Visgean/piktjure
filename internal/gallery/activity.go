package gallery

import (
	"context"
	"image"
	"log"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

type activity struct {
	running    atomic.Int32
	last       atomic.Int64
	idle       atomic.Bool
	transition sync.Mutex
	modelMu    sync.Mutex
}

func (g *Gallery) workerLimit() int {
	if g.activity.idle.Load() {
		return g.IdleWorkers
	}
	return g.Workers
}

// Activity comes from authorized requests or real browser input. River,
// scan notifications, live status streams and development polls do not count.
func (g *Gallery) touch() {
	if g.IdleAfter <= 0 {
		return
	}
	g.activity.transition.Lock()
	defer g.activity.transition.Unlock()
	g.activity.last.Store(time.Now().UnixNano())
	if g.activity.idle.Swap(false) {
		g.read.pool.SetMaxIdleConns(4)
		g.notifyJobs()
		log.Printf("Gallery active: up to %d workers", g.Workers)
	}
}

func (g *Gallery) enterIdle(now time.Time) bool {
	g.activity.transition.Lock()
	defer g.activity.transition.Unlock()
	if g.IdleAfter <= 0 || g.activity.idle.Load() || now.Sub(time.Unix(0, g.activity.last.Load())) < g.IdleAfter {
		return false
	}
	g.activity.idle.Store(true)
	g.read.pool.SetMaxIdleConns(1)
	g.notifyJobs()
	log.Printf("Gallery idle: up to %d background workers", g.IdleWorkers)
	return true
}

func (g *Gallery) monitorActivity(ctx context.Context) {
	tick := time.NewTicker(min(g.IdleAfter, 5*time.Second))
	defer tick.Stop()
	var trim time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if g.enterIdle(now) {
				g.gpu.release()
				g.activity.modelMu.Lock()
				if g.activity.idle.Load() {
					g.inference.close()
				}
				g.activity.modelMu.Unlock()
				trim = time.Time{}
			}
			if !g.activity.idle.Load() || now.Before(trim) {
				continue
			}
			trim = now.Add(30 * time.Second)
			// Finished image decodes and reconciliation scans can leave a large heap.
			// Return it to the OS without continuously forcing collections.
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			if stats.HeapSys-stats.HeapReleased > 48<<20 {
				_ = g.write.exec("PRAGMA shrink_memory")
				_ = g.read.exec("PRAGMA shrink_memory")
				debug.FreeOSMemory()
			}
		}
	}
}

func (g *Gallery) analyzePhoto(ctx context.Context, img *image.RGBA) (row, error) {
	g.activity.modelMu.Lock()
	defer g.activity.modelMu.Unlock()
	defer func() {
		if g.activity.idle.Load() {
			g.inference.close()
		}
	}()
	if !g.inference.ready {
		if err := g.inference.open(g.Models); err != nil {
			g.inference.close()
			return nil, err
		}
	}
	return g.inference.analyze(ctx, img)
}
