package gallery

import "strings"

func specification() row {
	paths := row{}
	for key, summary := range map[string]string{
		"GET sync/catalogue.sqlite":    "Private SQLite v1 metadata snapshot, ETag is the quoted SHA-256 of the response bytes",
		"PUT sync/notes/{id}":          "Conditionally set the manual note on an asset",
		"PUT sync/faces/{id}":          "Conditionally confirm a face name",
		"PUT sync/saved/{key}":         "Conditionally store a saved search by SHA-256 of its name",
		"GET photos/{id}/video":        "Video stream with byte range support",
		"GET photos/{id}/cached-thumb": "Existing 480px JPEG only, never queued",
		"GET photos/thumb-manifest":    "Active IDs, hashes and optional thumb_etag in ID order, 2000 per page",
		"POST photos/cached-thumbs":    "Stream up to 500 existing JPEGs as multipart/mixed with per-item X-Photo-ID and X-Status",
		"POST session/pair":            "Start or poll terminal approval using the client cookie",
		"POST photos/match":            "Match up to 500 SHA-256 hashes against active files",
		"POST apple/photos":            "Import Apple Photos captions and faces for exact file matches",
		"GET session":                  "Check current browser approval without starting a request (204 or 401)",
		"GET viewports":                "Most common device-pixel viewing sizes",
		"POST viewport":                "Record a foreground media view",
		"GET review":                   "List processing photos or review history",
		"GET review/cached-thumb":      "Existing review JPEG or embedded thumbnail only, by path and stamp or id",
		"GET review/image":             "Review thumbnail or 2048px preview",
		"POST review":                  "Mark, file or restore one reviewed file",
		"GET display":                  "Saved gallery appearance and timeline settings",
		"POST display":                 "Save gallery appearance and timeline settings",
		"GET places/day":               "Last observed city for a calendar day, including carried-forward estimates",
		"GET timeline":                 "Matching month sections with counts and cover IDs, undated last",
		"GET photos":                   "Paginated photographs with normalized metadata",
		"GET photos/{id}":              "Asset properties, active paths, local annotations and faces",
		"GET photos/{id}/exif":         "Extracted source metadata",
		"GET photos/{id}/thumbnail":    "480px JPEG",
		"GET photos/{id}/preview":      "2048px JPEG",
		"GET photos/{id}/original":     "Read-only original file download",
		"GET facets":                   "Counts of cameras, lenses, years and orientations",
		"GET map":                      "Clusters with count, centre, bounds and representative ID",
		"GET folders":                  "Folder hierarchy including imported Studio metadata",
		"GET albums":                   "Alias of folders",
		"GET index/status":             "Queue counters, scan health and recent failures",
		"GET events":                   "Processing status stream",
		"GET faces/unassigned":         "Unassigned individual face IDs, asset IDs, normalized boxes and photo dimensions",
		"POST faces/assign":            "Assign an existing or new name to 1–200 unassigned face IDs, atomically",
		"POST people/visibility":       "Hide or restore a person in People by exact name",
		"GET people":                   "Person counts",
		"GET similar":                  "Closest images to an asset by cosine similarity",
		"GET saved":                    "Local saved searches",
		"POST activity":                "Report user input to wake the active worker pool",
		"POST index/rescan":            "Schedule a discovery pass",
		"POST jobs/pause":              "Pause claiming new jobs",
		"POST jobs/resume":             "Resume processing",
		"POST jobs/cancel":             "Cancel active or pending jobs, optionally by kind or target",
		"POST jobs/reprocess":          "Restart matching jobs",
		"POST jobs/retry":              "Retry failed jobs",
		"POST annotations":             "Save text by asset ID and source",
		"POST analysis":                "Save local embeddings and face detections",
		"POST faces/name":              "Confirm or correct an individual face",
		"POST saved":                   "Store or delete a named search",
	} {
		method, path, _ := strings.Cut(key, " ")
		params := []row{}
		if strings.Contains(path, "{id}") {
			params = append(params, row{"name": "id", "in": "path", "required": true, "schema": row{"type": "integer"}})
		}
		keys := ""
		if path == "photos" || path == "map" || path == "facets" || path == "timeline" {
			keys = "media period q id place country folder public screenshot gps bbox camera make lens year month category person face from to iso minIso maxIso focal minFocal maxFocal shutter aperture minAperture maxAperture"
		}
		if path == "timeline" || path == "photos" {
			keys += " inbox"
		}
		if path == "review" && method == "GET" {
			keys = "view"
		}
		if path == "review/cached-thumb" {
			keys = "path stamp id"
		}
		if path == "review/image" {
			keys = "path stamp id large play compatible"
		}
		if path == "photos/{id}/preview" || path == "photos/{id}/video" {
			keys = "vw vh edge"
		}
		if path == "photos/{id}/video" {
			keys += " stream compatible"
		}
		if path == "people" {
			keys = "hidden"
		}
		if path == "faces/unassigned" {
			keys = "after limit"
		}
		if path == "places/day" {
			keys = "date"
		}
		if path == "photos/{id}/original" {
			keys = "inline"
		}
		if path == "timeline" {
			keys += " sort"
		}
		if path == "photos" {
			keys += " sort limit offset grid around"
		}
		if path == "photos/thumb-manifest" {
			keys = "after limit"
		}
		if path == "map" {
			keys += " zoom"
		}
		if path == "similar" {
			keys = "id"
		}
		for _, k := range strings.Fields(keys) {
			params = append(params, row{"name": k, "in": "query", "schema": row{"type": "string"}})
		}
		responses := row{"200": row{"description": summary}, "400": row{"description": "Request failed"}}
		if strings.HasSuffix(path, "thumbnail") || strings.HasSuffix(path, "preview") {
			responses["202"] = row{"description": "Queued. Retry after one second."}
		}
		if path == "review/cached-thumb" {
			responses["200"] = row{"description": summary, "content": row{"image/jpeg": row{"schema": row{"type": "string", "format": "binary"}}}}
			responses["404"] = row{"description": "No current file or cached thumbnail"}
		}
		if path == "photos/{id}/cached-thumb" {
			responses["404"] = row{"description": "No cached thumbnail"}
			responses["304"] = row{"description": "Unchanged"}
		}
		if path == "photos/{id}/video" {
			responses["206"] = row{"description": "Requested bytes"}
			responses["202"] = row{"description": "Preparing compatible stream"}
		}
		op := row{"summary": summary, "parameters": params, "responses": responses}
		if path == "sync/catalogue.sqlite" {
			op["parameters"] = []row{{"name": "If-None-Match", "in": "header", "schema": row{"type": "string"}}}
			op["responses"] = row{"200": row{"description": summary, "content": row{"application/vnd.sqlite3": row{}}}, "304": row{"description": "Unchanged"}, "503": row{"description": "Snapshot in progress"}}
		}
		if method == "PUT" {
			if strings.HasSuffix(path, "{key}") {
				params = append(params, row{"name": "key", "in": "path", "required": true, "schema": row{"type": "string"}})
			}
			for _, header := range []string{"Origin", "If-Match", "If-None-Match"} {
				params = append(params, row{"name": header, "in": "header", "required": header == "Origin", "schema": row{"type": "string"}})
			}
			op["parameters"] = params
			required := []string{"library", "value"}
			if strings.Contains(path, "saved") {
				required = append(required, "name")
			} else {
				required = append(required, "hash")
			}
			if strings.Contains(path, "faces") {
				required = append(required, "box")
			}
			props := row{}
			for _, key := range required {
				props[key] = row{"type": "string"}
			}
			op["requestBody"] = row{"required": true, "content": row{"application/json": row{"schema": row{"type": "object", "properties": props, "required": required}}}}
			op["responses"] = row{"204": row{"description": "Stored or already identical"}, "400": row{"description": "Invalid input"}, "403": row{"description": "Invalid origin"}, "409": row{"description": "Library or target mismatch"}, "412": row{"description": "Conflicting edit"}, "428": row{"description": "Missing precondition"}}
		}
		if path == "session/pair" {
			op["responses"] = row{"202": row{"description": "Approval pending, keep cookie and display code"}, "204": row{"description": "Approved, keep session cookie"}}
		}
		if path == "activity" || path == "session" {
			responses = row{"204": row{"description": summary}}
			op["responses"] = responses
		}
		if method == "POST" && path != "session/pair" && path != "activity" && path != "index/rescan" && path != "jobs/pause" && path != "jobs/resume" {
			op["requestBody"] = row{"content": row{"application/json": row{"schema": row{"type": "object"}}}}
		}
		if path == "display" && method == "POST" {
			schema := row{"type": "object", "properties": row{"zoom": row{"type": "integer", "minimum": minZoom, "maximum": maxZoom}}}
			op["requestBody"] = row{"required": true, "content": row{"application/json": row{"schema": schema}}}
		}
		if path == "faces/assign" || path == "people/visibility" {
			props := row{"name": row{"type": "string", "minLength": 1}}
			field := "hidden"
			if path == "faces/assign" {
				field = "ids"
				props[field] = row{"type": "array", "minItems": 1, "maxItems": 200, "uniqueItems": true, "items": row{"type": "integer", "minimum": 1}}
				responses["409"] = row{"description": "One or more faces no longer available for assignment"}
			} else {
				props[field] = row{"type": "boolean"}
			}
			op["requestBody"] = row{"required": true, "content": row{"application/json": row{"schema": row{"type": "object", "properties": props, "required": []string{"name", field}}}}}
		}
		if path == "photos/cached-thumbs" {
			item := row{"type": "object", "required": []string{"id"}, "properties": row{"id": row{"type": "integer", "minimum": 1}, "etag": row{"type": "string", "maxLength": 128}}}
			schema := row{"type": "object", "required": []string{"items"}, "properties": row{"items": row{"type": "array", "minItems": 1, "maxItems": 500, "items": item}}}
			op["requestBody"] = row{"required": true, "content": row{"application/json": row{"schema": schema}}}
			responses["200"] = row{"description": summary, "content": row{"multipart/mixed": row{}}}
		}
		if paths["/"+path] == nil {
			paths["/"+path] = row{}
		}
		paths["/"+path].(row)[strings.ToLower(method)] = op
	}
	return row{"openapi": "3.1.0", "info": row{"title": "Piktjure", "version": "1.0.0"}, "servers": []row{{"url": "/api/v1"}}, "paths": paths}
}
