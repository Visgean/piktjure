package gallery

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func (g *Gallery) watch(ctx context.Context) {
	fd, e := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if e != nil {
		return
	}
	defer syscall.Close(fd)
	refresh := func() {
		_ = filepath.WalkDir(g.Root, func(p string, d fs.DirEntry, e error) error {
			if e == nil && d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") {
					return fs.SkipDir
				}
				_, _ = syscall.InotifyAddWatch(fd, p, syscall.IN_CREATE|syscall.IN_CLOSE_WRITE|syscall.IN_MOVED_TO|syscall.IN_MOVED_FROM|syscall.IN_DELETE)
			}
			return nil
		})
	}
	refresh()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	buf := make([]byte, 65536)
	dirty := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			n, _ := syscall.Read(fd, buf)
			if n > 0 {
				dirty = true
				continue
			}
			if dirty {
				refresh()
				g.Trigger()
				dirty = false
			}
		}
	}
}
