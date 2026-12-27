package web

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt in because ordinary Go builds only need the embedded assets.
func TestDevelopment(t *testing.T) {
	if os.Getenv("PIKTJURE_TEST_DEV") == "" {
		t.Skip("set PIKTJURE_TEST_DEV=1 to exercise Node and webpack")
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	src, e := os.Getwd()
	must(e)
	t.Chdir(t.TempDir())
	must(os.MkdirAll("web/public", 0700))
	must(os.MkdirAll("web/src", 0700))
	must(os.Symlink(filepath.Join(src, "node_modules"), "web/node_modules"))
	write := func(path, text string) { t.Helper(); must(os.WriteFile("web/"+path, []byte(text), 0600)) }
	for _, name := range []string{"dev.cjs", "dev-loader.cjs", "index.html", "reload.cjs"} {
		data, e := os.ReadFile(filepath.Join(src, name))
		must(e)
		write(name, string(data))
	}
	must(os.CopyFS("web/src", os.DirFS(filepath.Join(src, "src"))))
	t.Setenv("PIKTJURE_DEV_IDLE_MS", "2000")
	assets, stop, e := Development(t.Context())
	must(e)
	defer stop()
	read := func(name string) string {
		t.Helper()
		data, e := fs.ReadFile(assets, name)
		must(e)
		return string(data)
	}
	revision := func() map[string]string {
		var version map[string]string
		must(json.Unmarshal([]byte(read("revision.json")), &version))
		return version
	}
	changed := func(key, previous string) {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for time.Now().Before(until) {
			if revision()[key] != previous {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s edit was not published", key)
	}
	initial := revision()
	write("src/design.css", "body{color:lime}")
	changed("css", initial["css"])
	if !strings.Contains(read("design.css"), "color:lime") || revision()["js"] != initial["js"] {
		t.Fatal("CSS should update independently")
	}
	before := revision()["js"]
	write("src/main.tsx", "document.title='Edited template'")
	changed("js", before)
	if !strings.Contains(read("main.js"), "Edited template") {
		t.Fatal("JS missing")
	}
	if !strings.Contains(read("main."+before+".hot-update.json"), "main") {
		t.Fatal("no hot update for running client")
	}
	write("index.html", "<title>Edited HTML</title>")
	changed("html", initial["html"])
	if !strings.Contains(read("index.html"), "Edited HTML") {
		t.Fatal("HTML missing")
	}
	// Let the compiler release its memory, then check a cold wake-up.
	time.Sleep(2600 * time.Millisecond)
	before = revision()["js"]
	write("src/main.tsx", "document.title='Edited after idle'")
	changed("js", before)
	if !strings.Contains(read("main.js"), "Edited after idle") {
		t.Fatal("missing cold rebuild")
	}
}
