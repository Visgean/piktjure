package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"piktjure/internal/gallery"
	"piktjure/web"
	"runtime"
	"syscall"
	"time"
)

func main() {
	home, _ := os.UserHomeDir()
	cache, _ := os.UserCacheDir()
	var cfg gallery.Config
	flag.StringVar(&cfg.Root, "root", filepath.Join(home, "Dropbox", "Photos"), "photo library")
	flag.StringVar(&cfg.Processing, "processing", filepath.Join(home, "Dropbox", "Cargas de cámara"), "phone upload inbox (empty to disable)")
	flag.StringVar(&cfg.Data, "data", filepath.Join(home, ".local", "share", "piktjure"), "local state")
	flag.StringVar(&cfg.Cache, "cache", filepath.Join(cache, "piktjure"), "derivative cache")
	flag.StringVar(&cfg.Cities, "cities", "auto", "local cities CSV for place matching (auto or empty to disable)")
	flag.StringVar(&cfg.IgnoreCountries, "ignore-countries", "SJ,GH,RS", "country codes excluded from day estimates only, comma separated")
	flag.StringVar(&cfg.Models, "models", "", "optional directory with local inference models")
	flag.DurationVar(&cfg.IdleAfter, "idle-after", 2*time.Minute, "time without gallery activity before reducing resource usage (0 disables)")
	flag.IntVar(&cfg.IdleWorkers, "idle-workers", 1, "maximum background jobs while idle (0 defers jobs until active)")
	flag.BoolVar(&cfg.GPU, "gpu", true, "try OpenCL GPU image resizing while active")
	flag.IntVar(&cfg.Workers, "workers", min(16, runtime.GOMAXPROCS(0)), "total concurrent River jobs across all photo tasks")
	flag.DurationVar(&cfg.Interval, "interval", 10*time.Minute, "full reconciliation interval")
	flag.StringVar(&cfg.PublicOrigin, "public-origin", "", "exact HTTPS origin served by a trusted reverse proxy")
	bind := flag.String("bind", "0.0.0.0", "IPv4 address to listen on")
	approve := flag.String("approve", "", "approve the code displayed in a browser and exit")
	revoke := flag.Bool("revoke-all", false, "sign out all browsers and cancel pending requests")
	port := flag.String("port", "8028", "HTTP port")
	dev := flag.Bool("dev", false, "watch web sources and hot reload the browser from this checkout")
	scan := flag.Bool("scan", false, "discover files, queue jobs and exit")
	flag.Parse()
	if *approve != "" || *revoke {
		if *approve != "" && *revoke {
			log.Fatal("choose one access command")
		}
		if e := gallery.ManageAccess(cfg.Data, *approve, *revoke); e != nil {
			log.Fatal(e)
		}
		if *revoke {
			log.Print("All browser sessions revoked")
		} else {
			log.Print("Browser approved")
		}
		return
	}
	if cfg.Workers < 1 || cfg.Workers > 16 || cfg.IdleWorkers < 0 || cfg.IdleWorkers > cfg.Workers || cfg.IdleAfter < 0 || cfg.Interval < time.Second {
		log.Fatal("invalid concurrency or interval")
	}
	g, e := gallery.Open(cfg)
	if e != nil {
		log.Fatal(e)
	}
	defer g.Close()
	if *scan {
		if e = g.Scan(); e != nil {
			log.Fatal(e)
		}
		return
	}
	l, e := net.Listen("tcp4", net.JoinHostPort(*bind, *port))
	if e != nil {
		log.Fatal(e)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	assets := web.Files()
	if *dev {
		log.Print("Building development frontend…")
		var stop func()
		assets, stop, e = web.Development(ctx)
		if e != nil {
			log.Print(e)
			l.Close()
			return
		}
		defer stop()
	}
	s := &http.Server{Handler: g.Handler(assets), ReadHeaderTimeout: 5 * time.Second}
	if e = g.Start(ctx); e != nil {
		log.Fatal(e)
	}
	go terminalApprovals(g)
	log.Printf("Piktjure listening on %s with terminal approval. Use Tailscale or another encrypted connection for remote access.", l.Addr())
	go func() { <-ctx.Done(); s.Close() }()
	if e = s.Serve(l); e != http.ErrServerClosed {
		log.Print(e)
	}
}
