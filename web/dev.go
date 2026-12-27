package web

import (
	"context"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Development runs the local frontend compiler only on explicit request.
// The HTTP server exposes its output, never the source tree or node_modules.
func Development(ctx context.Context) (fs.FS, func(), error) {
	dir, err := os.MkdirTemp("", "piktjure-web-")
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	start := func() (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, "node", "dev.cjs", dir)
		cmd.Dir = "web"
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		return cmd, cmd.Start()
	}
	cmd, err := start()
	if err != nil {
		cancel()
		os.RemoveAll(dir)
		return nil, nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			err := cmd.Wait()
			if ctx.Err() != nil {
				return
			}
			if cmd.ProcessState.ExitCode() != 75 {
				log.Printf("web watcher stopped: %v", err)
				return
			}
			if !waitForEdit(ctx) {
				return
			}
			cmd, err = start()
			if err != nil {
				log.Printf("restart web watcher: %v", err)
				return
			}
		}
	}()
	stop := func() { cancel(); <-done; os.RemoveAll(dir) }
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			stop()
			return nil, nil, fmt.Errorf("web watcher exited before first build")
		case <-tick.C:
			if _, err = os.Stat(filepath.Join(dir, "revision.json")); err == nil {
				root, e := os.OpenRoot(dir)
				if e != nil {
					stop()
					return nil, nil, e
				}
				return root.FS(), func() { root.Close(); stop() }, nil
			}
		}
	}
}

// Wait without keeping webpack or its module graph resident. A fresh compiler
// starts on the next source edit. reload.cjs can fall back to a page reload
// if there is no incremental update spanning the two builds.
func waitForEdit(ctx context.Context) bool {
	snapshot := func() map[string]time.Time {
		files := map[string]time.Time{}
		for _, root := range []string{"web/src", "web/public", "web/index.html", "web/dev.cjs", "web/dev-loader.cjs", "web/reload.cjs"} {
			_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					if info, e := d.Info(); e == nil {
						files[path] = info.ModTime()
					}
				}
				return nil
			})
		}
		return files
	}
	before := snapshot()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
			if !maps.Equal(before, snapshot()) {
				return true
			}
		}
	}
}
