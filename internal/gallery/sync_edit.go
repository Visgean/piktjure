package gallery

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

type catalogueEdit struct {
	Library string  `json:"library"`
	Value   *string `json:"value"`
	Hash    string  `json:"hash"`
	Box     string  `json:"box"`
	Name    string  `json:"name"`
}

func valueTag(value string) string { return fmt.Sprintf(`"%x"`, digest(value)) }

func (g *Gallery) syncEdit(w http.ResponseWriter, r *http.Request, path string) {
	// The outer handler checks the origin when supplied. Native writes
	// additionally require it, even when the session cookie is valid.
	if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") == "" {
		http.Error(w, "Origin required", 403)
		return
	}
	kind, key, ok := strings.Cut(path, "/")
	if !ok || (kind != "notes" && kind != "faces" && kind != "saved") {
		http.NotFound(w, r)
		return
	}
	match, absent := r.Header.Get("If-Match"), r.Header.Get("If-None-Match")
	if match == "" && absent == "" {
		http.Error(w, "Precondition required", 428)
		return
	}
	valid := absent == "*" && match == "" && kind != "faces"
	if absent == "" && len(match) == 66 && match[0] == '"' && match[65] == '"' {
		h, err := normalizeHash(match[1:65])
		valid = err == nil && h == match[1:65]
	}
	if !valid || len(r.Header.Values("If-Match"))+len(r.Header.Values("If-None-Match")) != 1 {
		http.Error(w, "Invalid precondition", 400)
		return
	}
	var edit catalogueEdit
	if err := decodeNative(http.MaxBytesReader(w, r.Body, 1<<20), &edit); err != nil || edit.Value == nil || edit.Library == "" {
		http.Error(w, "Invalid edit", 400)
		return
	}
	if edit.Library != filepath.Base(g.Cache) {
		http.Error(w, "Library changed", 409)
		return
	}
	if kind == "saved" {
		if strings.TrimSpace(edit.Name) == "" || key != fmt.Sprintf("%x", digest(edit.Name)) {
			http.Error(w, "Search name mismatch", 409)
			return
		}
	} else {
		id, err := strconv.ParseInt(key, 10, 64)
		hash, hashErr := normalizeHash(edit.Hash)
		if err != nil || id <= 0 || hashErr != nil || (kind == "faces" && edit.Box == "") {
			http.Error(w, "Invalid asset identity", 400)
			return
		}
		edit.Hash = hash
	}
	var status int
	err := g.write.tx(func(c conn) error {
		var err error
		status, err = edit.apply(c, kind, key, match)
		return err
	})
	if err != nil {
		http.Error(w, "Could not save edit", 500)
		return
	}
	w.WriteHeader(status)
}

// The writer begins IMMEDIATE, so a web edit cannot land between
// checking the client's base value and applying the replacement.
func (e catalogueEdit) apply(c conn, kind, key, match string) (int, error) {
	var rows []row
	var err error
	const live = `a.live=1 AND a.hash=? AND EXISTS(SELECT 1 FROM files WHERE asset=a.id AND active=1)`
	switch kind {
	case "notes":
		rows, err = c.query(`SELECT n.asset present,n.text value FROM assets a
 LEFT JOIN notes n ON n.asset=a.id AND n.source='manual' WHERE a.id=? AND `+live, key, e.Hash)
	case "faces":
		rows, err = c.query(`SELECT f.id present,f.name value,f.confirmed FROM faces f
 JOIN assets a ON a.id=f.asset WHERE f.id=? AND f.box=? AND `+live, key, e.Box, e.Hash)
	case "saved":
		rows, err = c.query("SELECT name present,query value FROM saved WHERE name=?", e.Name)
	}
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 && kind != "saved" {
		return 409, nil
	}
	exists := len(rows) > 0 && rows[0]["present"] != nil
	if exists {
		old := rows[0].str("value")
		if old == *e.Value && (kind != "faces" || rows[0].num("confirmed") == 1) {
			return 204, nil
		}
		if kind == "faces" {
			old = rows[0].str("confirmed") + "\n" + old
		}
		if match != valueTag(old) {
			return 412, nil
		}
	} else if match != "" {
		return 412, nil
	}
	switch kind {
	case "notes":
		err = c.exec("INSERT OR REPLACE INTO notes(asset,source,text) VALUES(?,'manual',?)", key, *e.Value)
		if err == nil {
			err = c.exec("UPDATE files SET asset=asset WHERE asset=?", key)
		}
	case "faces":
		// Only the checked face is part of this conditional write.
		err = c.exec("UPDATE faces SET name=?,confirmed=1 WHERE id=?", *e.Value, key)
	case "saved":
		err = c.exec("INSERT OR REPLACE INTO saved(name,query) VALUES(?,?)", e.Name, *e.Value)
	}
	return 204, err
}
