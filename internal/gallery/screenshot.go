package gallery

import (
	"encoding/json"
	"strings"
)

// EXIF UserComment (0x9286) can start with an eight-byte encoding header.
// Match the entire comment so a caption mentioning screenshots isn't a tag.
func screenshotComment(comment string) bool {
	value := strings.TrimPrefix(comment, "ASCII\x00\x00\x00")
	return strings.EqualFold(strings.Trim(value, " \t\r\n\x00"), "Screenshot")
}

// Keep the EXIF signal independent of the path so renaming the last matching
// file cannot remove an embedded screenshot marker.
func migrateScreenshotEXIF(c conn) error {
	cols, e := c.query("SELECT name FROM pragma_table_info('assets') WHERE name='screenshot_exif'")
	if e != nil || len(cols) > 0 {
		return e
	}
	if e = c.exec("ALTER TABLE assets ADD COLUMN screenshot_exif INTEGER NOT NULL DEFAULT 0"); e != nil {
		return e
	}
	rows, e := c.query("SELECT id,exif FROM assets WHERE exif LIKE '%screenshot%'")
	if e != nil {
		return e
	}
	for _, r := range rows {
		var tags struct{ UserComment string }
		if json.Unmarshal([]byte(r.str("exif")), &tags) != nil || !screenshotComment(tags.UserComment) {
			continue
		}
		if e = c.exec("UPDATE assets SET screenshot_exif=1,screenshot=1 WHERE id=?", r["id"]); e != nil {
			return e
		}
	}
	return nil
}
