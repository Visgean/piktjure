package gallery

import (
	"encoding/json"
	"errors"
)

const minZoom = 18
const maxZoom = 330

func (g *Gallery) display() (row, error) {
	prefs := row{"theme": "System", "mode": "All Photos", "direction": "newest", "zoom": 180, "hideScreenshots": true, "scrollSpeed": 2.5}
	rows, e := g.read.query("SELECT value FROM settings WHERE key='display'")
	if e == nil && len(rows) > 0 {
		e = json.Unmarshal([]byte(rows[0].str("value")), &prefs)
	}
	return prefs, e
}

func (g *Gallery) saveDisplay(p row) (row, error) {
	if p == nil {
		return nil, errors.New("missing settings")
	}
	for _, key := range []string{"hideScreenshots", "scrollSpeed"} {
		if _, ok := p[key]; !ok {
			current, err := g.display()
			if err != nil {
				return nil, err
			}
			p[key] = current[key]
		}
	}
	if speed, ok := p["scrollSpeed"].(float64); !ok || speed < 1 || speed > 5 {
		return nil, errors.New("invalid scroll speed")
	}
	if _, ok := p["hideScreenshots"].(bool); !ok {
		return nil, errors.New("invalid hideScreenshots preference")
	}
	zoom, ok := p["zoom"].(float64)
	if !ok || zoom < minZoom || zoom > maxZoom || zoom != float64(int(zoom)) || len(p) != 6 {
		return nil, errors.New("invalid display settings or thumbnail size")
	}
	for key, choices := range map[string][]string{
		"theme":     {"Light", "Dark", "System"},
		"mode":      {"Years", "Months", "All Photos"},
		"direction": {"newest", "oldest"},
	} {
		valid := false
		for _, choice := range choices {
			if p[key] == choice {
				valid = true
				break
			}
		}
		if !valid {
			return nil, errors.New("invalid " + key)
		}
	}
	data, e := json.Marshal(p)
	if e != nil {
		return nil, e
	}
	return p, g.write.exec("INSERT OR REPLACE INTO settings VALUES('display',?)", string(data))
}
