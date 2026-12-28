# Local API

Use `http://127.0.0.1:8028/api/v1/`. The operation list and parameters are served at [openapi.json](http://127.0.0.1:8028/api/v1/openapi.json). All API requests except starting a pairing require a session cookie. POST /login starts a request. GET / with the pending cookie displays the approval code. After terminal approval, GET / again to exchange that pending cookie for a 365-day session. POST /logout revokes the cookie. Original files, GPS, faces and EXIF can be sensitive.

`GET /api/v1/session` returns 204 for an approved browser and 401 otherwise. It never requests approval. A gallery page or session check renews an approved session during its last 30 days. The offline worker uses the opaque `X-Piktjure-Cache` identifier and `X-Piktjure-Expires` (Unix seconds) to isolate saved responses by session. Neither header grants access.

## Native Mac client

Use the same cookie jar for all calls. POST `/api/v1/session/pair` with an empty body to start pairing. A 202 response sets a five-minute pending cookie and returns `{"code":"…"}`. Display the code for terminal approval. Repeat the POST with that cookie every two seconds until 204, then retain the replacement session cookie. Stop polling on cancellation or after five minutes. Check `GET /api/v1/session` on launch. Pair again on 401 with user confirmation. An approved client has the same access as the web gallery.

Regular `GET /api/v1/photos` rows include the original file's lowercase SHA-256 `hash` or null during indexing. Use `path` relative to the Dropbox library root. When a file is unavailable locally, request `photos/{id}/thumb` or `photos/{id}/preview`. For matching locally available originals in bulk, POST `/api/v1/photos/match` with `{"hashes":["…"]}` (1–500). Results are an array of `{hash,id,path}` in request order. Unmatched entries have null id and path. Compare the original bytes, since edits and re-encoding change the digest.

POST `/api/v1/apple/photos` with JSON, 1–50 items, up to 1 MiB per request. Example with a placeholder hash:

```json
{"items":[{"hash":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","favorite":true,"title":"Trip","caption":"A walk","faces":[{"name":"Ada","box":[0.1,0.2,0.2,0.3]}]}],"dryRun":true}
```

The response looks like `{"matched":1,"unmatched":0,"faces":1}`. Counts reflect input items and supplied face rectangles on matching active assets, including repeats. Set `dryRun` to true to validate without changing the catalogue. False or omitted applies the batch in one transaction. Invalid input fails the batch with 400. Unmatched hashes are skipped. Only hash is required per item.

Boxes use normalized upright coordinates [left, top, width, height] from the top left. Up to 100 faces per item. Importing the same box again updates the Apple suggestion and preserves confirmed names. No vectors are required. Detail rows expose `faces[].model` and `notes[].source` as `apple-photos`. Title and favorite are under `apple_photos` on photo detail. Omitted fields and manual notes survive later imports. Nonempty captions are searchable. Neither the Apple library nor Dropbox files are modified by this endpoint.

## Offline catalogue and conditional edits

The authenticated Mac client can download `GET /api/v1/sync/catalogue.sqlite`. This is a private SQLite 3 file with `user_version=1` and media type `application/vnd.sqlite3`. The server builds a fresh database from one consistent transaction on a read-only attachment. The quoted ETag is the lowercase SHA-256 of the file. Send it back in `If-None-Match` to receive 304 without a body when unchanged. The server still builds and hashes the snapshot on each check. Only one export runs at once. Retry a 503 after the indicated delay.

The client should verify the file and library ID before replacing its local snapshot. Keep unsent edits separately. The file contains sensitive relative paths, locations, face names, annotations and saved searches across the approved library, including private folders. It contains no originals, thumbnail data, raw EXIF, face embeddings, credentials, operational tables or inactive assets. Dropbox handles original files.

- `library(id)` contains one stable library identifier.
- `assets` includes live asset metadata, dedicated camera flag, video duration and codec, and place fields with observation date.
- `files(path,folder,asset,size,public,description,alt,pos)` contains active locations in source row order.
- `albums(path,secret,collect,count,cover)` contains active albums, JSON collection metadata or null, recursive counts and cover asset IDs.
- `notes(asset,source,text)`, `faces(id,asset,box,name,confirmed)` and `saved(name,query)` supply the base values for edits.

For PUT requests include the approved cookie, exact server `Origin`, JSON object containing `library` and string `value`, and exactly one precondition. Hash strings as UTF-8 bytes with SHA-256. Use lowercase hex and quote the digest in `If-Match`. For a new note or search use `If-None-Match: *`.

| URL under /api/v1 | Additional JSON fields | Input for the existing value digest |
| --- | --- | --- |
| PUT sync/notes/{assetID} | hash of the original | Current manual note text |
| PUT sync/faces/{faceID} | hash of the original and exact box string | Confirmed flag as 0 or 1, one LF, then current name |
| PUT sync/saved/{key} | name of the search | Current query string |

The saved search key is the unquoted SHA-256 hex digest of the name. Successful writes and retries with the same final value return 204. A face write confirms just that face. A note writes only the manual source. Missing preconditions return 428, invalid input 400, invalid origin 403, missing session 401, library or target mismatch 409 and a different concurrent value 412. On conflict, preserve the edit, refresh the snapshot and show both values. No sync route deletes data or changes Dropbox files.

## Cache-only thumbnail sync

All four routes require an approved session. They read the catalogue and cached files only. A cache miss never schedules work. Check for `/photos/cached-thumbs` in the authenticated OpenAPI document before enabling bulk sync.

1. For the initial grid, use `GET photos?grid=cached&limit=500&offset=0` with normal list pagination and filters. Each row has the regular photo fields plus optional `tiny` (base64 JPEG) and `thumb_etag` (opaque validator for the 480px thumbnail).
   The browser overview adds `compact=1` to `grid=cached` for the lightweight grid fields. It uses existing tiny JPEGs or cached 480px thumbnails without scheduling generation.
2. For repeat syncs, use `GET photos/thumb-manifest?after=0&limit=2000`. It returns active assets ordered by ascending ID with `id`, nullable `hash` and optional `thumb_etag`. Set `after` to the last ID on each page. Stop on a short page. Start each new sync at zero so replacements and deletions are visible. Only reconcile deletions after a complete scan.
3. Fetch missing or changed thumbnails with `POST photos/cached-thumbs`. Send 1–500 items, each containing a positive numeric ID and optionally the ETag of the locally stored JPEG. Skip assets with no advertised thumbnail. Preserve the quotes in the ETag string.

```json
{"items":[{"id":123},{"id":456,"etag":"\"abcd-1234\""}]}
```

A successful response is HTTP 200 with a `multipart/mixed` boundary. Each requested item produces one part in input order. Read MIME header names case-insensitively. Each part supplies `X-Photo-ID`, `X-Status` and `Content-Length`. Status 200 includes raw JPEG bytes and an ETag. Status 304 means the supplied tag matches and has an empty body. Status 404 means an inactive asset or missing derivative and also has an empty body. Check lengths and the closing boundary before declaring a batch complete. Retry incomplete items. Use `GET photos/{id}/cached-thumb` for one cached JPEG, with HTTP 404 on miss.

## Read the catalogue

```sh
api=http://127.0.0.1:8028/api/v1
jar=$(mktemp)
trap 'rm -f "$jar"' EXIT
curl -fsS -c "$jar" -X POST http://127.0.0.1:8028/login
curl -fsS -b "$jar" http://127.0.0.1:8028/ | grep '<code>'
# Type approve CODE in the server terminal before continuing.
curl -fsS -b "$jar" -c "$jar" http://127.0.0.1:8028/
curl -b "$jar" "$api/photos?year=2019&camera=X-T3&lens=XF35mmF2&limit=50"
curl -b "$jar" "$api/photos?public=true&q=train&minIso=800"
curl -b "$jar" "$api/photos?folder=public%2FPortugal"
curl -b "$jar" "$api/facets?year=2019"
curl -b "$jar" "$api/map?bbox=12,48,19,52&zoom=7"
curl -b "$jar" "$api/photos/1"
curl -b "$jar" "$api/photos/1/exif"
```

Use `camera=any` for recognized dedicated cameras. A specific model such as `camera=X-T3` still matches that exact model. Omit the camera parameter to include phones and photos without camera metadata.

GET photos?around=123 returns a compact list of up to seven photos in the current filtered order, with the selected photo and three neighbors on each side when available. Each entry contains an id and zero-based idx. An optional offset hints at the selected photo's index. If the hint is stale, the server resolves its current position. A missing photo returns an empty list.

GET photos?grid=1 accepts the same filters and pagination as photos. It returns compact grid rows with an optional tiny field containing a base64-encoded JPEG up to 64px on its longest side. Use photos/{id}/thumb for the 480px version.

GET display reads the catalogue display preferences. POST display replaces them with a JSON object such as `{"theme":"System","mode":"All Photos","direction":"newest","zoom":180,"scrollSpeed":2.5,"hideScreenshots":true}`. When hideScreenshots is true (the default), Photos requests screenshot=0 unless the user overrides the filter. API queries without this filter still include all images. Themes are Light, Dark and System. Modes are Years, Months and All Photos. Direction is newest or oldest. ScrollSpeed (JSON key `scrollSpeed`) ranges from 1 (native) to 5 and defaults to 2.5. Zoom is an integer target width from 18 to 330 pixels. API clients should pass sort=oldest to both timeline and photos for ascending order.

GET places/day?date=2020-03-02 returns the calendar day and, when known, the city label, country code (`cc`), administrative areas, city centre, last observed timestamp and `place_source`. A day with no earlier GPS evidence or a future date returns only `day`.

GET photos and GET photos/{id} include `place`, `cc`, `admin1`, `admin2`, `place_lat`, `place_lon` and `place_source` (gps, inferred or null). The original `lat` and `lon` fields stay unchanged. Filter by exact `place` from the response, or by two-letter `country`. Text search also matches city names, regions and country codes. The map and bbox filter use GPS first and city centres for estimates. Each cluster includes the number of inferred photos in `inferred`. Use `gps=1` for GPS only.

GET timeline returns filtered month sections with period, n, cover and an optional `places` array of up to three city labels ranked by matching photo count. A null period denotes the final Undated group. Use period=YYYY-MM or period=undated on photos to page within a section. When EXIF lacks a usable date, a recognized filename yields source=filename and a taken value of YYYY-MM-DD or YYYY-MM-DDTHH:MM:SS. Otherwise both fields are null. Use screenshot=1 for screenshots or screenshot=0 to exclude them, independently of the orientation category. The screenshot flag combines an EXIF UserComment marker with filename and folder detection. Photo details include screenshot_exif for the embedded marker alone. File modification times are used only for change detection.

All photo filters combine with AND. Use the exact camera model and a lens substring. Month is zero-padded. Dates use YYYY-MM-DD. A GPS filter of 1 selects geotagged photos and 0 selects photos without original GPS, including inferred locations. Bounds are west,south,east,north. Category selects portrait, landscape or square. The text query matches prefixes. A folder path is relative to the library. An empty folder selects the root. Pagination uses limit (1–500) and offset. Results are newest first unless sort=oldest or album order applies.

The photo detail endpoint returns the content hash when ready, source paths, notes and face regions. The EXIF endpoint returns decoded TIFF and GPS fields. Unknown tags use numeric names. Vendor maker notes are not expanded. Request thumbnail, preview or original under photos/{id}. Use `original?inline=1` for browser display of JPEG, PNG, GIF and WebP files. For HEIC, RAF and DNG, this option serves a high-quality JPEG at the available rendering resolution. Omit the query parameter to download the unchanged file. Successful thumbnail and preview responses use a private five-minute cache with Vary Cookie and ETag revalidation. A 202 response queues or prioritizes a derivative and is never cached. Retry after one second and check index/status for errors. Media is never uploaded.

## Control work

GET index/status returns the current River concurrency limit (workers), active ceiling (max_workers), idle flag, resize backend (resize), queue counters, up to 100 failures and the latest scan outcome. GET events streams status as server-sent events and sends idle keepalives. POST activity wakes the worker pool on browser input and returns 204. Status polling and events do not wake workers. POST index/rescan schedules discovery. POST jobs/pause and jobs/resume control worker admission. In-flight decoders may finish. Discovery continues while paused.

POST jobs/retry, jobs/cancel and jobs/reprocess accept an optional object with kind, target or folder. Without filters these commands apply to all eligible jobs. The target is a string containing a numeric asset ID or an album path. Jobs are versioned, retry transient failures up to three attempts and recover on restart. A failed sidecar import keeps the previous successful metadata.

```sh
curl -b "$jar" -X POST "$api/index/rescan"
curl -b "$jar" -H 'Content-Type: application/json' -d '{"kind":"metadata","folder":"public/Portugal"}' "$api/jobs/reprocess"
curl -b "$jar" -H 'Content-Type: application/json' -d '{"name":"Fuji 2019","query":"camera=X-T3&year=2019"}' "$api/saved"
curl -b "$jar" -H 'Content-Type: application/json' -d '{"id":1,"source":"assistant-v1","text":"tram crossing a bridge"}' "$api/annotations"
```

Use a distinct source for each annotation producer. The viewer uses manual. Reusing the same source replaces the previous text for that asset.

## People and face review

All endpoints below use the approved session cookie.

- `GET faces/unassigned?after=0&limit=60` returns unnamed faces on active assets in ascending face ID order. Use the last ID as the next cursor. The maximum limit is 200. Each object includes `id` (face ID), `asset` (photo ID), `box` (JSON text containing normalized upright x, y, width and height), `model`, `hash`, `width`, `height` and `taken`. Photo metadata can be null. Embeddings are omitted.
- `POST faces/assign` with `{"ids":[11,12],"name":"Ada"}` confirms the selected faces only and returns `{"assigned":2}`. Use 1–200 distinct positive face IDs and an existing or new nonblank name up to 256 UTF-8 bytes. If any face has disappeared or already has a name, the entire request fails with 409. Refresh before retrying. Use `faces/name` to correct a name on an individual face.
- `face=123` filters photos, timeline, facets and map by face ID. Results include the source photo and likely matches from the same recognition model (cosine above 0.55). For an imported box without a vector, one unambiguous overlapping local detection can supply it. Otherwise only the source photo appears. This search never assigns names.
- `GET people` lists visible names and the unnamed group, with distinct photo counts. `GET people?hidden=1` lists only hidden names. Its representative asset ID may be null when all matching photos are offline.
- `POST people/visibility` with `{"name":"Ada","hidden":true}` hides an exact name across the library. Use false to restore it. This preference affects People and the assignment picker. It leaves photos, explicit person searches, detail labels and face recognition intact. All clients share the preference. The offline v1 snapshot does not contain visibility settings.

## Optional local inference

The base install handles EXIF, captions, GPS, folder membership and orientation. For machine learning, point -models to a local directory outside the library. The application does not download weights. Inference runs in-process using the Go ONNX Runtime binding. Set `PIKTJURE_ONNX_LIBRARY` to the matching runtime shared library path if it is outside the system search path.

- Face recognition uses YuNet (2023 stride 8, 16 and 32 heads) and SFace ONNX files named yunet.onnx and sface.onnx. The Go worker aligns detected landmarks before computing embeddings.
- For labels and image embeddings, supply a CLIP ONNX export at clip/model.onnx, standard CLIP vocab.json and merges.txt under clip/, and labels.txt at the top level, one candidate per line. The model must accept 224x224 RGB pixel_values, input_ids with dynamic prompt batch and 77 positions, and optionally attention_mask. It must output image_embeds and logits_per_image. The top three candidates with probability at least 0.1 become searchable notes. Existing PyTorch weights require an ONNX export.

Restart with the flag to queue existing hashed photographs. Reprocess the analysis queue after changing weights. Face matches are suggestions using cosine similarity above 0.55. Name a face in the viewer to suggest matches on existing and new images. Review suggestions before relying on them. Click a face to correct its name. Similar images compares stored vectors on demand, so large vector collections may be slow. The model-dependent code requires validation with your chosen weights.

An external local agent can also POST analysis with a stable numeric id, model identifier and optional labels string, embedding array and faces array. Each face needs a box [x,y,width,height] normalized to the upright image and its own embedding array. Supply the same model identifier only for compatible vectors. POST faces/name with id (the face ID) and name to confirm a name. GET similar?id=1 returns up to 50 related images.

## Processing

- The browser adds `inbox=1` to timeline, grid and around requests to include unreviewed and green uploads. These temporary negative IDs are valid for read-only detail, thumb, cached-thumb, preview and inline image requests while the path and stamp match. Use the existing review endpoints with the returned path and stamp for playback and actions. Catalogue clients that merge Processing separately should omit the flag.
- `GET review?view=inbox` lists phone uploads with per-file stamps, size in bytes, media (photo or video), screenshot hint (0 or 1), and optional taken (local ISO date or datetime), source, width, height and duration in seconds. Hints come from filenames and previously indexed files with matching stamps. Listing never decodes media. Use `source:"inbox"` for review actions regardless of date source. `view=trash` lists pending red, trashed and recently filed records.
- `GET review/cached-thumb?path=…&stamp=…` or `?id=…` returns the existing 360px review JPEG, an indexed gallery thumbnail, or an embedded JPEG EXIF thumbnail. A missing or changed file or missing thumbnail returns 404. This route never renders or queues work. Ordinary web thumbnails and video posters populate the review cache.
- `GET review/image?path=…&stamp=…` serves an inbox thumbnail. Use `id` instead for a history record, and add `large=1` for a 2048px preview or `inline=1` for the same zoom quality as the gallery.
- `POST review` accepts JSON with `action` of `red`, `green` or `clear`, the exact `path` and `stamp`, plus `source: "inbox"` for uploads or `asset` for a catalogue location. Red authorizes a file move after 24 hours and permanent deletion 30 days after that move.
- Send `{"action":"file","id":"…","month":"2026-12"}` for one green upload or `{"action":"undo","id":"…"}` to cancel or restore a review record. Moves never replace an existing file.

## Videos and viewing sizes

- Use `media=video` on timeline, photo, facet and map queries. Video rows have a numeric `duration` in seconds and a `codec`. Stills have null duration. An optional `paired` ID in detail links a same-folder HEIC and MOV. The EXIF endpoint includes video container tags.
- `GET photos/{id}/video` supports HTTP byte ranges. Send `vw` and `vh` in device pixels to select a prepared copy. HEAD returns `X-Piktjure-Stream`. Pass this as `stream` for subsequent range requests to keep the representation stable. Add `compatible=1` to queue a compatible stream when needed. Retry a 202 after two seconds. A failed or cancelled transcode can be retried from Tasks. For Processing, add `play=1` to the review image URL and optionally `compatible=1`.
- `POST viewport` records a foreground view, for example `{"id":42,"width":1920,"height":1080,"nearby":[43,41]}`. The viewer waits 750 ms and reports physical pixels. `GET viewports` shows the ten most frequent rounded sizes. `GET photos/{id}/preview?vw=1920&vh=1080` chooses an available JPEG or falls back to the standard preview. Prefetch requests do not record views.
