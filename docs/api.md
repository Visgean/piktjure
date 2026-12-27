# Local API

Use `http://127.0.0.1:8028/api/v1/`. The operation list and parameters are served at [openapi.json](http://127.0.0.1:8028/api/v1/openapi.json). All API requests require a session cookie. POST /login starts a request. GET / with the pending cookie displays the approval code. After terminal approval, GET / again to exchange that pending cookie for a 365-day session. POST /logout revokes the cookie. Original files, GPS, faces and EXIF can be sensitive.

`GET /api/v1/session` returns 204 for an approved browser and 401 otherwise. It never requests approval. A gallery page or session check renews an approved session during its last 30 days. The offline worker uses the opaque `X-Piktjure-Cache` identifier and `X-Piktjure-Expires` (Unix seconds) to isolate saved responses by session. Neither header grants access.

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

GET display reads the catalogue display preferences. POST display replaces them with a JSON object such as `{"theme":"System","mode":"All Photos","direction":"newest","zoom":180,"scrollSpeed":2.5,"hideScreenshots":true}`. When hideScreenshots is true (the default), Photos requests screenshot=0 unless the user overrides the filter. API queries without this filter still include all images. Themes are Light, Dark and System. Modes are Years, Months and All Photos. Direction is newest or oldest. ScrollSpeed (JSON key `scrollSpeed`) ranges from 1 (native) to 5 and defaults to 2.5. Zoom is an integer target width from 36 to 330 pixels. API clients should pass sort=oldest to both timeline and photos for ascending order.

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

## Optional local inference

The base install handles EXIF, captions, GPS, folder membership and orientation. For machine learning, point -models to a local directory outside the library. The application does not download weights. Inference runs in-process using the Go ONNX Runtime binding. Set `PIKTJURE_ONNX_LIBRARY` to the matching runtime shared library path if it is outside the system search path.

- Face recognition uses YuNet (2023 stride 8, 16 and 32 heads) and SFace ONNX files named yunet.onnx and sface.onnx. The Go worker aligns detected landmarks before computing embeddings.
- For labels and image embeddings, supply a CLIP ONNX export at clip/model.onnx, standard CLIP vocab.json and merges.txt under clip/, and labels.txt at the top level, one candidate per line. The model must accept 224x224 RGB pixel_values, input_ids with dynamic prompt batch and 77 positions, and optionally attention_mask. It must output image_embeds and logits_per_image. The top three candidates with probability at least 0.1 become searchable notes. Existing PyTorch weights require an ONNX export.

Restart with the flag to queue existing hashed photographs. Reprocess the analysis queue after changing weights. Face matches are suggestions using cosine similarity above 0.55. Name a face in the viewer to suggest matches on existing and new images. Review suggestions before relying on them. Click a face to correct its name. Similar images compares stored vectors on demand, so large vector collections may be slow. The model-dependent code requires validation with your chosen weights.

An external local agent can also POST analysis with a stable numeric id, model identifier and optional labels string, embedding array and faces array. Each face needs a box [x,y,width,height] normalized to the upright image and its own embedding array. Supply the same model identifier only for compatible vectors. POST faces/name with id (the face ID) and name to confirm a name. GET similar?id=1 returns up to 50 related images.

## Processing

- `GET review?view=inbox` lists phone uploads with per-file stamps. `view=trash` lists pending red, trashed and recently filed records.
- `GET review/image?path=…&stamp=…` serves an inbox thumbnail. Use `id` instead for a history record, and add `large=1` for a 2048px preview or `inline=1` for the same zoom quality as the gallery.
- `POST review` accepts JSON with `action` of `red`, `green` or `clear`, the exact `path` and `stamp`, plus `source: "inbox"` for uploads or `asset` for a catalogue location. Red authorizes a file move after 24 hours and permanent deletion 30 days after that move.
- Send `{"action":"file","id":"…","month":"2026-12"}` for one green upload or `{"action":"undo","id":"…"}` to cancel or restore a review record. Moves never replace an existing file.

## Videos and viewing sizes

- Use `media=video` on timeline, photo, facet and map queries. Video rows have a numeric `duration` in seconds and a `codec`. Stills have null duration. An optional `paired` ID in detail links a same-folder HEIC and MOV. The EXIF endpoint includes video container tags.
- `GET photos/{id}/video` supports HTTP byte ranges. Send `vw` and `vh` in device pixels to select a prepared copy. HEAD returns `X-Piktjure-Stream`. Pass this as `stream` for subsequent range requests to keep the representation stable. Add `compatible=1` to queue a compatible stream when needed. Retry a 202 after two seconds. A failed or cancelled transcode can be retried from Tasks. For Processing, add `play=1` to the review image URL and optionally `compatible=1`.
- `POST viewport` records a foreground view, for example `{"id":42,"width":1920,"height":1080,"nearby":[43,41]}`. The viewer waits 750 ms and reports physical pixels. `GET viewports` shows the ten most frequent rounded sizes. `GET photos/{id}/preview?vw=1920&vh=1080` chooses an available JPEG or falls back to the standard preview. Prefetch requests do not record views.
