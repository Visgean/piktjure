# Piktjure

A local photo catalogue for a Dropbox-synced directory. Go serves the React application and API on all IPv4 interfaces by default. SQLite stores the catalogue, queue, imported metadata, saved searches and local edits. No account or Dropbox API is needed.

## Run

From this checkout, run `./piktjure` and open [127.0.0.1:8028](http://127.0.0.1:8028). The first launch discovers files, imports album metadata and runs background jobs. The Tasks page shows progress and failures. The first hash pass reads the whole library, so allow time and disk bandwidth. Photos must be synced locally. Opening online-only placeholders could cause Dropbox to download files.

The server reads `~/Dropbox/Photos` and treats paths under lowercase `public/` as public. This tag never publishes a file. An approved browser has full access, including originals and changes to the catalogue.

1. Click **Request access** in your browser. The code is valid for five minutes.
2. Type `approve CODE` in the running server terminal. Alternatively, run `./piktjure -approve CODE` in a second terminal on the server. If using a custom catalogue, supply the same `-data` path.
3. The browser opens automatically. Sessions last 365 days across restarts. Opening or resuming the gallery online during the final 30 days renews approval for another year. Approve only codes from trusted browsers. Sign out under Settings or run `./piktjure -revoke-all` to revoke every session and pending request.

The default bind address exposes the login page on every reachable IPv4 interface. For remote access, open the server's Tailscale IP on port 8028 from a trusted device on your tailnet. The app uses plain HTTP, so use it locally or over an encrypted connection to protect the session cookie and photos. Restrict inbound traffic with your firewall. Use `-bind 127.0.0.1` to allow only local connections or bind to the machine's Tailscale IPv4 address to listen on that address alone.

## Install on iPhone

For offline support use a dedicated HTTPS origin. For example, with a TLS reverse proxy on the same machine, preserve the original Host header and forward requests to 127.0.0.1 port 8028. Replace the example hostname with your own.

```sh
./piktjure -bind 127.0.0.1 -public-origin https://photos.example.com
```

This flag allows that exact HTTPS origin and sets Secure cookies for it. It does not configure TLS or publish the server. Keep the proxy private when possible. The existing HTTP address still works for online browsing.

In Safari choose **Share → Add to Home Screen → Open as Web App → Add**. Open the icon and approve that session once if prompted. Piktjure checks for an existing approval automatically when the login screen appears or resumes.

On a trusted device, enable **Settings → This device → Browse offline** and visit the photos you want available. This reloads the app and saves recent views in browser storage, including paths, dates, locations and other photo details. Limits are 96 catalogue responses, 400 thumbnails and 32 previews. Only previously loaded views can work offline. Some may be evicted by the browser. Videos, originals, raw EXIF and edits require a connection.

Disable the switch to erase offline copies, or sign out while connected. Remote revocation cannot reach a disconnected device. The worker checks session expiry before serving saved data and clears it on a failed approval check. Avoid enabling this on shared or managed devices.

## Options

| Option | Default | Purpose |
| --- | --- | --- |
| `-root` | `~/Dropbox/Photos` | Read-only image and album tree |
| `-processing` | `~/Dropbox/Cargas de cámara` | Phone upload inbox. Set to an empty string to disable the inbox |
| `-data` | `~/.local/share/piktjure` | SQLite catalogue, lock and optional local tiles |
| `-cache` | user cache directory under `piktjure/` | Regenerable thumbnails and previews |
| `-bind` | `0.0.0.0` | IPv4 address to listen on |
| `-public-origin` | empty | Exact HTTPS origin of a trusted reverse proxy |
| `-port` | 8028 | HTTP port |
| `-approve CODE` | | Approve a pending browser and exit |
| `-revoke-all` | false | Sign out all browsers and cancel pending requests |
| `-interval` | 10m | Reconciliation interval alongside Linux inotify |
| `-cities` | `auto` | Local reverse-geocoder CSV. Pass `-cities=""` to stop place indexing |
| `-ignore-countries` | `SJ,GH,RS` | Skip these country codes when estimating daily locations. Pass an empty string to include all countries |
| `-workers` | Available CPU threads, capped at 16 | Active River worker limit (1–16) |
| `-idle-after` | 2m | Time without browsing before reducing memory and concurrency. Zero disables idle mode |
| `-idle-workers` | 1 | Idle job limit. Use 0 to defer processing until you return |
| `-gpu` | true | Try OpenCL for large image resizes while active. Use `-gpu=false` for CPU only |
| `-models` | disabled | Optional offline inference directory |
| `-scan` | false | Discover and enqueue, then exit without starting HTTP or workers |

Use separate state directories for different libraries. Stop the app before copying the data directory as a backup. Keep the database, including WAL files, out of Dropbox. Deleting the catalogue loses manual annotations, saved searches and named faces. Cached derivatives can be rebuilt. A read-only mount for the source directory is supported.

## Videos and viewing sizes

The timeline includes MP4, M4V, MOV, WebM, MKV, AVI, MTS, M2TS and 3GP files. **Videos** filters the timeline. Duration badges, posters, capture dates, location and camera information come from the file when available. Info links a HEIC to a matching MOV in the same folder by basename. This is a filename heuristic. Both items stay visible and file actions apply separately.

Go workers run the local `ffprobe` and `ffmpeg` executables for metadata, posters and conversions. Both must be on PATH. The player can stream the original with seeking and fullscreen controls. When playback fails it requests an H.264 MP4 with AAC audio if present. CUDA decoding and NVENC encoding are attempted when GPU use is enabled and the NVIDIA device is available, with CPU fallback. Processing and Trash also play videos. Their compatibility conversions run on demand.

The library viewer reports its available width and height in device pixels after 750 ms of stable viewing in the foreground. Dimensions are rounded to 64 pixels. SQLite keeps local counts per size and up to 500 recently viewed asset IDs with last-view times. **Tasks** lists common sizes. After three views at a size, the two most popular qualifying sizes guide River's `rendition` jobs. The server prioritizes the current item and up to six neighbors. When the popular sizes change it also prepares recently viewed items and the newest 250 by capture date. Scans include up to 250 recent additions. The server defers new adaptive jobs while idle.

Prepared copies use the photo or video's aspect ratio, up to 3840 pixels on the long side. A standard 2048px preview remains available for photos. Adaptive copies share a 20 GiB disk target, trimmed oldest first after each video and every 64 photos. Daily maintenance removes copies older than 30 days. Temporary files can require additional space. These limits exclude the regular photo cache.

## People

Open **People → Unassigned** to select one or more faces of the same person. Choose an existing name or type a new one and press **Assign**. Open the photo from the link under a face to see it in context. To correct an existing label, open the photo’s Info panel and select the face.

Use **Hide** under a person to remove them from People and the name picker. Restore them from **People → Hidden**. This changes the shared People list only. Photos remain in the library and their face labels stay intact.

## Processing and Trash

All Photos includes unreviewed and green phone uploads in date order. Items without a date appear at the end. Use **Info → Open in Processing** to review one. Red items leave the feed immediately. Filing is still manual. Inbox items support date and screenshot filters and stay outside equipment, people, location and text searches until indexed.

Open **Processing** to review top-level photos and videos from the phone inbox. Open a photo, then press **+** or **=** for green, **−** for red or **0** to clear. Marking advances to the next photo. Choose the destination month and confirm **File green** to move all green uploads into `Photos/YYYY/phone/MM`. The initial choice is December 2026. Other uploads stay put. Videos follow the same review workflow. Nested folders and sidecars are untouched.

Press **X** to toggle selection in the viewer or on a focused thumbnail. Ctrl-click or Cmd-click also selects thumbnails. Selection lasts until you change views or filters. **Delete** marks the displayed photo for Trash without advancing. With a selection, Delete asks before marking the selected files. Repeated marks preserve the original deadline. Use **Undo** to cancel. The Keep and Reject buttons and +/− shortcuts are exclusive to Processing. For duplicate copies open a specific folder from Info. Red schedules a real move after 24 hours to `.piktjure-trash` under the library root. **Trash** lists pending moves, trashed photos and recently filed uploads. Undo cancels a pending rejection or restores the original path. Filed uploads have a 30-day undo history and stay in the library when that history expires. Trashed files are permanently removed 30 days after the actual move. Dropbox can sync moves and deletions to your other devices. Catalogue metadata and derivative caches can persist.

The cleanup timer runs at startup and once a minute independently of indexing pause. Offline deadlines are processed when the server returns. Review requires writable locations on the same Linux filesystem. Existing destinations, symlinks, changed files and missing source directories block operations. Keep the local database backed up because it maps trash filenames to original paths. All approved browsers can use these controls.

## Background jobs

River uses one shared pool backed by the local SQLite catalogue. Interactive previews take priority, followed by visible thumbnails, then album imports, metadata, hashing and categories, then bulk thumbnails, bulk previews and analysis. Interactive image requests and thumbnails can use the full pool. The background preview limit is two below the active limit, with a minimum of one. Discovery runs separately.

**Tasks** shows the current mode, worker limit and resize backend. Opening photos and interacting with the gallery restore active mode. Status streams and frontend development polling do not count as activity. After two minutes without interaction, running jobs can finish and the server admits one background job at a time. Discovery continues. Model inference waits until you return. The server releases GPU and model resources, shrinks the SQLite read pool and gives unused Go heap memory back to the OS. The browser drops inactive queries and prefetched viewer images. Processing a large image or rescanning files can still temporarily increase memory use.

OpenCL is optional and loaded locally at runtime. The first large thumbnail or preview checks GPU output against the CPU resizer. If the check fails, the server uses the CPU. Workers share one OpenCL context and program. Up to 16 independent queues reuse their own input, intermediate and output buffers, limited to 500 MB per queue and 8 GB total excluding driver overhead. Idle mode releases all queues and buffers. Tasks reports the number of concurrent requests (including transfers), allocated buffer capacity and average CPU conversion and OpenCL times since startup. OpenCL time includes buffer growth, transfers, queue waits and both resize passes. Neither timing includes file reads, decoding or JPEG encoding. Decoding, JPEG encoding and optional ONNX analysis still run on CPU. Existing cached previews need no conversion.

The first startup migrates existing jobs automatically. The catalogue retains progress and failures and submits small batches to River. Pausing stops new work while active tasks finish. After a restart, interrupted jobs return to the queue.

## Frontend hot reload

From the checkout, start the built server with `./piktjure -dev` (or `make dev`). Keep any library flags you normally use. Stop an existing server first so the catalogue and port are free. Open or refresh [127.0.0.1:8028](http://127.0.0.1:8028) once.

The development flag starts a local Node and webpack watcher using the installed web dependencies. TypeScript and React edits load automatically and may reset component state. CSS updates in place. Editing `web/index.html` refreshes the page. Compilation errors appear in the terminal. A visible browser checks for updates on the same origin every 600 ms. After two minutes without edits the compiler exits and Go watches for changes. The next edit restarts the compiler and may trigger a page reload. The generated files live in a temporary directory, separate from the embedded release bundle.

Go changes still require rebuilding and restarting. Without `-dev`, the server serves its embedded build and starts no watcher.

## Build and test

Linux, Go 1.26+, a C compiler, libheif and Little CMS 2 development files, and Node 22.12+ with npm. On Ubuntu, install `libheif-dev liblcms2-dev` and run `go mod download`. Go workers decode EXIF, YAML, JPEG, GIF, PNG and WebP in-process. They call libheif for HEIC and Little CMS for RGB profile conversion. RAF and DNG use embedded JPEG previews. Uncompressed 16-bit Bayer DNGs without a JPEG get an approximate white-balanced preview. Missing previews and unreadable files appear under Tasks.

- `make build` installs the web dependencies, bundles the Natural Earth basemap with Vite and builds the Go executable.
- `make offline` builds with existing React, TypeScript, Leaflet, Markdown, TanStack Query and webpack packages. It preserves any existing offline map assets under web/dist.
- `PIKTJURE_TEST_DEV=1 make test` also tests live React, CSS and HTML edits in a temporary checkout.
- `make test` runs the Go suite including the decoder integration tests.
- `PIKTJURE_SCALE=250000 make test` adds a synthetic query benchmark.
- `PIKTJURE_TEST_ROOT="$HOME/Dropbox/Photos" make test` scans a real library into temporary state and runs sample jobs. This leaves no permanent catalogue.
- `go test -buildvcs=false -race ./...` runs the race detector.

Normal builds use country outlines from world-atlas and city labels from the public-domain IANA zone.tab. The offline build also supports a local equirectangular earth.jpg in web/dist. Optional detailed XYZ PNG tiles go under the data directory in `tiles/{z}/{x}/{y}.png`. The map starts in **Offline** mode. Select **Local tiles** for your own tiles or **OpenStreetMap (online)** for street detail. Your browser remembers the choice on this device. Online mode requests map tiles directly from OpenStreetMap, revealing your IP, the gallery origin and the areas and zoom levels you view. Photo files, labels and search filters stay local. Select Offline to stop external requests.

## Gallery

Use the dropdowns for year, camera and lens. Filters adds dates, ISO, aperture, focal length, exposure time in seconds, orientation and GPS. Text search covers file paths, captions, alt text, notes, cities, administrative regions and country codes. Save search stores a dynamic collection. On map carries your current filters into the map. Browse this area brings the visible bounds back to the gallery. Use the arrow keys, I and Escape in the viewer. Pinch on a touchscreen or trackpad over the grid to change thumbnail size, or over an open photo to zoom around the gesture and pan. Ctrl+wheel works too.

### Photo details and places

On screens up to 880 CSS pixels wide, the photo roll opens as a continuous grid. Tap the floating menu to show navigation, filters and month headings. The date rail stays visible in focus mode. Swipe horizontally to change photos in the viewer or Processing. Pinch to zoom, then drag to pan. Return to fit before swiping to another photo. Info starts closed on mobile.

All Photos supports target widths from 18 to 330 pixels. At 48 pixels and below, the grid fills rows across months and pins the year near the left edge. Pinching anchors the row under the gesture. Slider and button changes anchor the center. The overview reads existing cached thumbnails in 240-item batches. Larger sizes use 48-item pages per month. Existing tiles stay visible as columns change. Visible tiles above 540 device pixels can load a larger preview after settling.

The viewer reuses the visible grid thumbnail and loads a 2048px JPEG immediately. It prefetches up to three previews in each direction in the current filtered order. The first pinch to enlarge a photo loads the original JPEG, PNG, GIF or WebP behind the preview in the gallery, Processing and Trash. HEIC uses a full-resolution JPEG conversion. RAF and DNG use the largest available camera rendering or supported DNG decode. The preview stays visible if decoding fails.

River automatically queues missing 2048px previews for existing and new assets under **Tasks → preview**. New previews use JPEG quality 85. Earlier previews are retained. The server reads originals to build the cache. Generation can consume substantial disk space. An average of 400 KiB per preview takes about 23 GiB for 60,000 photos.

Browsers may reuse 480px thumbnails privately for a day and previews for five minutes with the same session cookie. The grid reuses complete batches in memory for up to five minutes. Stored batches revalidate against the server using ETags so unchanged JPEGs need no retransmission. Original downloads use no-store. Sign-out clears the cookie and requests a browser cache clear. Revocation prevents new authenticated requests, but copies already on the device may remain visible.

Open folder follows the selected copy. All photos here finds every photo matched to the same city, including screenshots. Show on map opens the GPS position or the estimated city centre. Dashed gold markers include estimated positions.

The local River task `places` matches GPS to the nearest settlement in latitude/longitude coordinates, following photos_where. Auto discovery checks these locations in order.

1. `~/Dropbox/gits/experiments/use_where/cities_large.csv`
2. `~/p/where/photos_where/cities.csv`
3. `~/Dropbox/gits/experiments/use_where/cities.csv`

Without a CSV, original GPS and the offline map still work. You can supply a file with the header `lat,lon,name,admin1,admin2,cc` using `-cities`. The app reads the file locally. It rebuilds the index after relevant metadata changes and when it detects a changed CSV on startup.

**Filters → Where was I?** looks up a calendar day. The last eligible GPS observation on that day wins, carried forward through days without observations until the next known location. Dates before the first observation remain unknown. The default exclusions follow the local use_where notebook and affect only daily inference. Individual GPS photos retain their own locations. Undated photos can still be located by GPS.

Photos without GPS receive the daily city estimate. Long gaps, travel days, filename dates and borders can give inaccurate results. The catalogue keeps estimates separate from GPS and leaves EXIF and originals untouched. Month headings show up to three frequent places among matching photos.

### Navigation

Gallery pages have direct links such as `/photos`, `/photos/123`, `/cameras?year=2023` and `/folders/Public/Portugal`. Folder paths are relative to the library root. Older links using `?page=` still open. Back closes a photo opened from the grid, and Forward reopens it.

Each browser remembers up to 80 recent scroll positions in local storage, separately for each path, filter and timeline view. The timeline restores the month and row even when newer months have been added. Signing out clears these saved positions. Copied links include the path and filters, so check folder names and search terms before sharing.

In Settings, choose Light, Dark or System appearance and set the timeline direction, view and thumbnail size. System follows the device theme. Newest first is the default. Choose Oldest first to put recent dated photos at the bottom of the dated timeline. The sort button beside the calendar also reverses the order. The All Photos slider adjusts the target thumbnail width from 36 to 330 pixels. Changes are saved in the local catalogue and shared by browsers using that catalogue.

Choose **Camera Photos** in the sidebar, **Filters → All devices → Any camera** or **Equipment → Any camera** to see photos from recognized dedicated cameras. This uses EXIF make and model. Phones, tablets and unknown devices are excluded. Select All devices to clear the filter.

**Settings → Timeline → Hide screenshots in Photos** is on by default. Choose **All images** in Filters to include them temporarily. The Screenshots sidebar view, Public and Folders are independent of this preference. Filters can also show only screenshots or hide them. Detection checks the EXIF UserComment for the exact Screenshot marker, including its ASCII encoding header. It also checks filename and folder labels such as Screenshot, Screen Capture and Game screenshots. The first launch checks existing paths in SQLite. Moving or renaming an image updates its classification and any filename date.

In All Photos, wheel and trackpad scrolling defaults to 2.5×. Set Scroll speed to 1× for native scrolling. The grid batches up to 250 inline 64px previews per request. It estimates the viewport 180ms ahead and fetches up to two screens ahead in the direction of travel. It requests 480px thumbnails after you pause for 145ms. Existing libraries get a one-time `tiny` queue in Tasks. It builds previews from cached thumbnails. Until they are ready, the grid uses the existing thumbnails.

In All Photos, the transparent histogram on the right shows relative photo counts by year. Hover over the histogram to see up to three nearby years above the annual bars. Move along the rail to reveal monthly lines in the same histogram. Their intensity tapers off over six calendar months on either side. Months without matching photos are skipped. The other years compress while the photo grid stays fixed. Drag up or down through the months or select one directly. With the rail focused, use the arrow keys for months, Page Up and Page Down for years, and Home or End to reach either end of the timeline.

Timeline groups exact copies after hashing. Folder views retain every location. Paths and public status follow files. Asset notes follow a matched original. A byte-changing edit is a new asset. During import an ID can be provisional until hashing merges copies. The timeline uses EXIF dates first. When EXIF has no usable date, Piktjure tries an unambiguous year-first filename such as `2020-02-29 12.35.09.jpg` or `IMG_20220704_081234.jpg`. The info panel labels estimates. Ambiguous dates stay undated at the end. Years and Months show cover grids. Select a cover or use the calendar button to jump into All Photos. The first launch clears old file-date fallbacks in SQLite without rescanning originals.

Tintinburgh Studio remains the editor for album.yaml, info.md, alt.yaml and .secret. Piktjure reads ordering, covers, descriptions, embedded folders and collect rules. Public and secret are independent properties. Secret albums remain accessible locally. Imported sidecar values do not overwrite local notes.

See [API and inference](docs/api.md) for integrations.
