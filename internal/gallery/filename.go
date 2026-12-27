package gallery

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Require an entire calendar date, with digit boundaries on both sides.
// Restrict compact forms to avoid mistaking camera counters and social IDs for dates.
var dateToken = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)[0-9]{2}(?:-[0-9]{2}-[0-9]{2}|\.[0-9]{2}\.[0-9]{2}|_[0-9]{2}_[0-9]{2}|[0-9]{4})(?:[0-9]{6})?)(?:[^0-9]|$)`)
var stripSeparators = strings.NewReplacer("-", "", ".", "", "_", "")
var timeToken = regexp.MustCompile(`(?i)^(?: at |[ T_-]| - )([0-9]{1,2})([.:-]?)([0-9]{2})([.:-]?)([0-9]{2})(?:[.\x{202f} ]?(am|pm)\b|[^0-9]|$)`)
var screenName = regexp.MustCompile(`(?i)(?:^|[ /_.-])(?:screen[ _-]?(?:shots?|captures?)|sníme?k obrazovky|snímky obrazovky)(?:$|[ /_.(0-9-])`)

func filenameDate(path string) string {
	name := filepath.Base(path)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	match := dateToken.FindStringSubmatchIndex(name)
	if match == nil || dateToken.MatchString(name[match[3]:]) {
		return ""
	}
	start, end := match[2], match[3]
	token := name[start:end]
	tail := name[end:]
	if len(token) == 14 {
		tail = " " + token[8:]
		token = token[:8]
	}
	if len(token) == 8 && start > 0 && !strings.ContainsAny(name[start-1:start], " _-.") {
		return ""
	}
	day, e := time.Parse("20060102", stripSeparators.Replace(token))
	if e != nil {
		return ""
	}
	date := day.Format("2006-01-02")
	m := timeToken.FindStringSubmatch(tail)
	if m == nil || m[2] != m[4] {
		return date
	}
	if len(m[1]) == 1 {
		m[1] = "0" + m[1]
	}
	clock, format := m[1]+m[3]+m[5], "150405"
	if m[6] != "" {
		clock += strings.ToUpper(m[6])
		format = "030405PM"
	}
	t, e := time.Parse(format, clock)
	if e != nil {
		return date
	}
	return date + "T" + t.Format("15:04:05")
}

type nameHints struct {
	date             string
	conflict, screen bool
}

func (h *nameHints) add(path string) {
	h.screen = h.screen || screenName.MatchString(path)
	d := filenameDate(path)
	if d == "" || h.conflict {
		return
	}
	// Prefer a more precise time on the same day. Disagreeing copies are ambiguous.
	switch {
	case strings.HasPrefix(d, h.date):
		h.date = d
	case !strings.HasPrefix(h.date, d):
		h.conflict = true
		h.date = ""
	}
}

func (h nameHints) save(c conn, id any) error {
	var date, source any
	if h.date != "" {
		date = h.date
		source = "filename"
	}
	return c.exec(`UPDATE assets SET screenshot=(screenshot_exif OR ?),
 taken=CASE WHEN taken IS NULL OR source='filename' THEN ? ELSE taken END,
 source=CASE WHEN taken IS NULL OR source='filename' THEN ? ELSE source END WHERE id=?`, flag(h.screen), date, source, id)
}

func refreshNames(c conn, id any) error {
	rows, e := c.query("SELECT path FROM files WHERE asset=? AND active=1", id)
	if e != nil {
		return e
	}
	var h nameHints
	for _, r := range rows {
		h.add(r.str("path"))
	}
	return h.save(c, id)
}

// Upgrade existing libraries from catalogued paths alone, without decoding images.
func migrateNames(c conn) error {
	cols, e := c.query("SELECT name FROM pragma_table_info('assets') WHERE name='screenshot'")
	if e != nil {
		return e
	}
	if len(cols) > 0 {
		return migrateScreenshotEXIF(c)
	}
	if e = c.script(`ALTER TABLE assets ADD COLUMN screenshot INTEGER NOT NULL DEFAULT 0;
 CREATE INDEX screenshot_dates ON assets(screenshot,taken,id) WHERE screenshot=1;`); e != nil {
		return e
	}
	if e = migrateScreenshotEXIF(c); e != nil {
		return e
	}
	rows, e := c.query("SELECT f.asset,f.path,a.taken FROM files f JOIN assets a ON f.asset=a.id WHERE f.active=1")
	if e != nil {
		return e
	}
	hints := map[int64]nameHints{}
	for _, r := range rows {
		id := r.num("asset")
		h := hints[id]
		if r["taken"] == nil {
			h.add(r.str("path"))
		} else {
			h.screen = h.screen || screenName.MatchString(r.str("path"))
		}
		if h.screen || h.date != "" || h.conflict {
			hints[id] = h
		}
	}
	for id, h := range hints {
		if e = h.save(c, id); e != nil {
			return e
		}
	}
	return nil
}
