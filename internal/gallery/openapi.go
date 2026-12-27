package gallery

import "strings"

func specification() row {
	paths := row{}
	for key, summary := range map[string]string{
		"GET photos/{id}/video":     "Video stream with byte range support",
		"GET session":               "Check current browser approval without starting a request (204 or 401)",
		"GET viewports":             "Most common device-pixel viewing sizes",
		"POST viewport":             "Record a foreground media view",
		"GET review":                "List processing photos or review history",
		"GET review/image":          "Review thumbnail or 2048px preview",
		"POST review":               "Mark, file or restore one reviewed file",
		"GET display":               "Saved gallery appearance and timeline settings",
		"POST display":              "Save gallery appearance and timeline settings",
		"GET places/day":            "Last observed city for a calendar day, including carried-forward estimates",
		"GET timeline":              "Matching month sections with counts and cover IDs, undated last",
		"GET photos":                "Paginated photographs with normalized metadata",
		"GET photos/{id}":           "Asset properties, active paths, local annotations and faces",
		"GET photos/{id}/exif":      "Extracted source metadata",
		"GET photos/{id}/thumbnail": "480px JPEG",
		"GET photos/{id}/preview":   "2048px JPEG",
		"GET photos/{id}/original":  "Read-only original file download",
		"GET facets":                "Counts of cameras, lenses, years and orientations",
		"GET map":                   "Clusters with count, centre, bounds and representative ID",
		"GET folders":               "Folder hierarchy including imported Studio metadata",
		"GET albums":                "Alias of folders",
		"GET index/status":          "Queue counters, scan health and recent failures",
		"GET events":                "Processing status stream",
		"GET people":                "Person counts",
		"GET similar":               "Closest images to an asset by cosine similarity",
		"GET saved":                 "Local saved searches",
		"POST activity":             "Report user input to wake the active worker pool",
		"POST index/rescan":         "Schedule a discovery pass",
		"POST jobs/pause":           "Pause claiming new jobs",
		"POST jobs/resume":          "Resume processing",
		"POST jobs/cancel":          "Cancel active or pending jobs, optionally by kind or target",
		"POST jobs/reprocess":       "Restart matching jobs",
		"POST jobs/retry":           "Retry failed jobs",
		"POST annotations":          "Save text by asset ID and source",
		"POST analysis":             "Save local embeddings and face detections",
		"POST faces/name":           "Confirm or correct an individual face",
		"POST saved":                "Store or delete a named search",
	} {
		method, path, _ := strings.Cut(key, " ")
		params := []row{}
		if strings.Contains(path, "{id}") {
			params = append(params, row{"name": "id", "in": "path", "required": true, "schema": row{"type": "integer"}})
		}
		keys := ""
		if path == "photos" || path == "map" || path == "facets" || path == "timeline" {
			keys = "media period q id place country folder public screenshot gps bbox camera make lens year month category person from to iso minIso maxIso focal minFocal maxFocal shutter aperture minAperture maxAperture"
		}
		if path == "review" && method == "GET" {
			keys = "view"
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
		if path == "photos/{id}/video" {
			responses["206"] = row{"description": "Requested bytes"}
			responses["202"] = row{"description": "Preparing compatible stream"}
		}
		op := row{"summary": summary, "parameters": params, "responses": responses}
		if path == "activity" {
			responses = row{"204": row{"description": summary}}
			op["responses"] = responses
		}
		if method == "POST" && path != "activity" && path != "index/rescan" && path != "jobs/pause" && path != "jobs/resume" {
			op["requestBody"] = row{"content": row{"application/json": row{"schema": row{"type": "object"}}}}
		}
		if paths["/"+path] == nil {
			paths["/"+path] = row{}
		}
		paths["/"+path].(row)[strings.ToLower(method)] = op
	}
	return row{"openapi": "3.1.0", "info": row{"title": "Piktjure", "version": "1.0.0"}, "servers": []row{{"url": "/api/v1"}}, "paths": paths}
}
