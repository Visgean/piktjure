package gallery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riversqlite"
	"github.com/riverqueue/river/rivermigrate"
)

const defaultWorkers = 10

// All work shares a single River queue. Keep a bounded number of outstanding
// jobs of each kind so a backlog of hashes can't occupy workers waiting on a
// semaphore. Interactive thumbnails get their own priority in the same queue.
type lane struct {
	kind            string
	priority, limit int
	interactive     bool
}

var lanes = []lane{
	{"preview", 1, 0, true},
	{"thumb", 2, 0, true},
	{"transcode", 1, 1, false},
	{"album", 3, 2, false},
	{"metadata", 3, 6, false},
	{"hash", 3, 2, false},
	{"category", 3, 2, false},
	{"places", 3, 1, false},
	{"tiny", 4, 4, false},
	{"thumb", 4, 0, false},
	{"preview", 4, 0, false},
	{"rendition", 4, 1, false},
	{"analysis", 4, 1, false},
}

type photoJob struct {
	Task    string `json:"task"`
	Target  string `json:"target"`
	Version int64  `json:"version"`
}

func (photoJob) Kind() string { return "piktjure_photo" }

type photoWorker struct {
	river.WorkerDefaults[photoJob]
	gallery *Gallery
}

func (w *photoWorker) Timeout(j *river.Job[photoJob]) time.Duration {
	if j.Args.Task == "transcode" || j.Args.Task == "rendition" {
		return 2 * time.Hour
	}
	return 0
}

func (w *photoWorker) NextRetry(j *river.Job[photoJob]) time.Time {
	return time.Now().Add(time.Second << min(j.Attempt, 8))
}

type scheduler struct {
	process func(context.Context, string, string) (update, error)
	client  *river.Client[*sql.Tx]
	wake    chan struct{}
	limits  map[string]chan struct{}
}

func (g *Gallery) setupRiver() error {
	ctx := context.Background()
	driver := riversqlite.New(g.write.pool)
	migrator, e := rivermigrate.New(driver, nil)
	if e != nil {
		return e
	}
	if _, e = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); e != nil {
		return fmt.Errorf("migrate River: %w", e)
	}
	// jobs remains the gallery's durable progress record, including legacy jobs
	// and completed items that outlive River's automatic job retention.
	columns, e := g.write.query("SELECT name FROM pragma_table_info('jobs') WHERE name='river_id'")
	if e != nil {
		return e
	}
	if len(columns) == 0 {
		if e = g.write.exec("ALTER TABLE jobs ADD COLUMN river_id INTEGER"); e != nil {
			return e
		}
	}
	// The exclusive catalogue lock ensures there is no other live worker.
	// Unlink interrupted deliveries immediately instead of waiting for rescue.
	if e = g.write.c.script(`
 CREATE INDEX IF NOT EXISTS job_outbox ON jobs(kind,priority DESC,available) WHERE status='queued' AND river_id IS NULL;
 CREATE INDEX IF NOT EXISTS job_delivery ON jobs(river_id) WHERE river_id IS NOT NULL;
 CREATE TRIGGER IF NOT EXISTS invalidate_delivery AFTER UPDATE OF version,status ON jobs
 WHEN new.river_id IS NOT NULL AND (new.version<>old.version OR new.status IN ('done','cancelled','failed'))
 BEGIN UPDATE jobs SET river_id=NULL WHERE rowid=new.rowid; END;
 UPDATE jobs SET status='queued',river_id=NULL
 WHERE status='running' OR (river_id IS NOT NULL AND NOT EXISTS
 (SELECT 1 FROM river_job r WHERE r.id=jobs.river_id AND r.state IN ('available','scheduled','retryable','pending')));
 `); e != nil {
		return e
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, &photoWorker{gallery: g})
	client, e := river.NewClient(driver, &river.Config{
		Workers: workers, Queues: map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: g.Workers}},
		FetchCooldown: 5 * time.Millisecond, FetchPollInterval: 50 * time.Millisecond,
		RescueStuckJobsAfter: 3 * time.Hour, JobTimeout: 5 * time.Minute, MaxAttempts: 3,
	})
	if e != nil {
		return e
	}
	g.scheduler = scheduler{process: g.process, client: client, wake: make(chan struct{}, 1), limits: make(map[string]chan struct{})}
	for _, l := range lanes {
		if l.limit == 0 {
			l.limit = g.Workers
		}
		if cap(g.scheduler.limits[l.kind]) < l.limit {
			g.scheduler.limits[l.kind] = make(chan struct{}, l.limit)
		}
	}
	return nil
}

func (g *Gallery) notifyJobs() {
	select {
	case g.scheduler.wake <- struct{}{}:
	default:
	}
}
func (g *Gallery) startRiver(ctx context.Context) error {
	if e := g.scheduler.client.Start(context.Background()); e != nil {
		return e
	}
	g.wg.Go(func() {
		defer func() {
			stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if e := g.scheduler.client.Stop(stop); e != nil {
				if errors.Is(e, context.DeadlineExceeded) {
					_ = g.scheduler.client.StopAndCancel(context.Background())
					return
				}
				log.Print(e)
			}
		}()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		g.notifyJobs()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				// River can discard a delivery outside Work, e.g. after repeated
				// panics. Don't let it consume a submission slot indefinitely.
				if e := g.write.exec(`UPDATE jobs INDEXED BY job_delivery
 SET status='failed',finished=unixepoch(),error='River delivery ended unexpectedly'
 WHERE river_id IS NOT NULL AND NOT EXISTS
 (SELECT 1 FROM river_job r WHERE r.id=jobs.river_id AND r.finalized_at IS NULL)`); e != nil {
					log.Printf("River recovery: %v", e)
				}
			case <-g.scheduler.wake:
			}
			if g.paused.Load() {
				continue
			}
			if e := g.dispatch(ctx); e != nil && ctx.Err() == nil {
				log.Printf("River submission: %v", e)
			}
		}
	})
	return nil
}

// Insert and associate each River delivery atomically. No worker blocks while
// waiting for a task type to fall below its ceiling.
func (g *Gallery) dispatch(ctx context.Context) error {
	return g.write.tx(func(c conn) error {
		active, e := c.query("SELECT kind,priority>=100 urgent,count(*) n FROM jobs INDEXED BY job_delivery WHERE river_id IS NOT NULL GROUP BY kind,urgent")
		if e != nil {
			return e
		}
		idle := g.activity.idle.Load()
		available := g.IdleWorkers
		if idle {
			for _, r := range active {
				available -= int(r.num("n"))
			}
		}
		var batch []river.InsertManyParams
		for _, l := range lanes {
			if idle && len(batch) >= available {
				break
			}
			if idle && (l.kind == "analysis" || l.kind == "rendition" || l.kind == "transcode") {
				continue
			}
			if l.kind == "analysis" && g.Models == "" || l.kind == "places" && g.Cities == "" {
				continue
			}
			split := l.limit == 0 // preview and thumb share the full pool, with interactive priority
			limit := min(l.limit, g.Workers)
			if split {
				limit = g.Workers
				if !l.interactive && l.kind == "preview" {
					limit = max(1, g.Workers-2)
				}
			}
			for _, r := range active {
				if r.str("kind") == l.kind && (!split || l.interactive == (r.num("urgent") == 1)) {
					limit -= int(r.num("n"))
				}
			}
			if idle {
				limit = min(limit, available-len(batch))
			}
			if limit <= 0 {
				continue
			}
			where := ""
			if split {
				where = conditional(l.interactive, " AND priority>=100", " AND priority<100")
			}
			rows, e := c.query("SELECT target,version,attempts FROM jobs INDEXED BY job_outbox WHERE kind=? AND status='queued' AND river_id IS NULL AND available<=unixepoch()"+where+" ORDER BY priority DESC,available LIMIT ?", l.kind, limit)
			if e != nil {
				return e
			}
			for _, r := range rows {
				batch = append(batch, river.InsertManyParams{Args: photoJob{l.kind, r.str("target"), r.num("version")}, InsertOpts: &river.InsertOpts{Priority: l.priority, MaxAttempts: max(1, 3-int(r.num("attempts")))}})
			}
		}
		if len(batch) == 0 {
			return nil
		}
		results, e := g.scheduler.client.InsertManyTx(ctx, c.tx, batch)
		if e != nil {
			return e
		}
		for i, r := range results {
			a := batch[i].Args.(photoJob)
			if e = c.exec("UPDATE jobs SET river_id=? WHERE kind=? AND target=? AND version=?", r.Job.ID, a.Task, a.Target, a.Version); e != nil {
				return e
			}
		}
		return nil
	})
}

func (w *photoWorker) Work(ctx context.Context, j *river.Job[photoJob]) error {
	g, a := w.gallery, j.Args
	if g.paused.Load() {
		return river.JobSnooze(time.Second)
	}
	// A delivery may already be inside River when the idle limit changes.
	// Return unstarted work to the outbox without a retry or a failed attempt.
	running := g.activity.running.Add(1)
	defer g.activity.running.Add(-1)
	if (g.activity.idle.Load() && (int(running) > g.IdleWorkers || a.Task == "analysis" || a.Task == "rendition" || a.Task == "transcode")) ||
		(a.Task == "analysis" && g.Models == "") || (a.Task == "places" && g.Cities == "") {
		defer g.notifyJobs()
		return g.write.exec("UPDATE jobs SET status='queued',river_id=NULL WHERE river_id=? AND status IN ('queued','running')", j.ID)
	}
	// A superseded delivery can still be finishing after a manual reprocess.
	// Never let that overlap exceed the task cap, especially for ONNX sessions.
	gate, ok := g.scheduler.limits[a.Task]
	if !ok {
		return river.JobCancel(errors.New("unknown photo task"))
	}
	select {
	case gate <- struct{}{}:
		defer func() { <-gate; g.notifyJobs() }()
	default:
		return river.JobSnooze(time.Second)
	}
	args := []any{a.Task, a.Target, a.Version, j.ID}
	const match = "kind=? AND target=? AND version=? AND river_id=?"
	claimed, e := g.write.query("UPDATE jobs SET status='running',attempts=attempts+1 WHERE "+match+" AND status IN ('queued','running') RETURNING attempts", args...)
	if e != nil || len(claimed) == 0 {
		return e
	}
	apply, workErr := g.scheduler.process(ctx, a.Task, a.Target)
	if workErr == nil {
		workErr = g.write.tx(func(c conn) error {
			valid, e := c.query("SELECT 1 FROM jobs WHERE "+match+" AND status='running'", args...)
			if e != nil || len(valid) == 0 {
				return e
			}
			if apply != nil {
				if e = apply(c); e != nil {
					return e
				}
			}
			if e = c.exec("UPDATE jobs SET status='done',error='',finished=unixepoch() WHERE "+match, args...); e != nil {
				return e
			}
			_, e = river.JobCompleteTx[*riversqlite.Driver](ctx, c.tx, j)
			return e
		})
	}
	if workErr == nil {
		return nil
	}
	status := "queued"
	if j.Attempt >= j.MaxAttempts {
		status = "failed"
	}
	if e = g.write.exec("UPDATE jobs SET status=?,error=?,finished=unixepoch() WHERE "+match, append([]any{status, workErr.Error()}, args...)...); e != nil {
		return e
	}
	return workErr
}

// Pause both admission and River fetches, including work already submitted.
func (g *Gallery) setPaused(ctx context.Context, pause bool) error {
	e := g.write.tx(func(c conn) error {
		if e := c.exec("INSERT OR REPLACE INTO settings VALUES('paused',?)", flag(pause)); e != nil {
			return e
		}
		if pause {
			return g.scheduler.client.QueuePauseTx(ctx, c.tx, "*", nil)
		}
		return g.scheduler.client.QueueResumeTx(ctx, c.tx, "*", nil)
	})
	if e == nil {
		g.paused.Store(pause)
		g.notifyJobs()
	}
	return e
}

func (g *Gallery) control(ctx context.Context, clause string, args []any, cancel bool) error {
	defer g.notifyJobs()
	return g.write.tx(func(c conn) error {
		pending, e := c.query("SELECT river_id FROM jobs INDEXED BY job_delivery WHERE river_id IS NOT NULL AND "+clause, args...)
		if e != nil {
			return e
		}
		for _, r := range pending {
			if _, e = g.scheduler.client.JobCancelTx(ctx, c.tx, r.num("river_id")); e != nil {
				return e
			}
		}
		return c.exec("UPDATE jobs SET status='"+conditional(cancel, "cancelled", "queued")+"',version=version+1,attempts=0,error='',available=0,finished=0 WHERE "+clause, args...)
	})
}
func (g *Gallery) requestImage(ctx context.Context, kind string, id int64) error {
	defer g.notifyJobs()
	return g.write.tx(func(c conn) error {
		pending, e := c.query("SELECT river_id FROM jobs WHERE kind=? AND target=? AND status='queued' AND priority<100 AND river_id IS NOT NULL", kind, id)
		if e != nil {
			return e
		}
		for _, r := range pending {
			if _, e = g.scheduler.client.JobCancelTx(ctx, c.tx, r.num("river_id")); e != nil {
				return e
			}
		}
		return c.exec(`INSERT INTO jobs(kind,target,priority) VALUES(?,?,100)
   ON CONFLICT(kind,target) DO UPDATE SET priority=100,status='queued',version=version+1,
   attempts=CASE WHEN status='done' THEN 0 ELSE attempts END
   WHERE status='done' OR (status='queued' AND priority<100)`, kind, id)
	})
}
