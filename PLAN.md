# Piktjure roadmap

The first release targets one Linux workstation with a locally synced Dropbox library.

| Area | State |
| --- | --- |
| Local Go server, SQLite and read-only discovery | Implemented |
| Shared River pool for metadata, thumbnails, previews, hashes and categorization | Implemented |
| React timeline, folders, viewer, EXIF filters and saved searches | Implemented |
| Tintinburgh sidecars, public membership and smart collections | Implemented, compare with production site on more albums |
| Offline map, geographic filters, task controls | Implemented, needs browser smoke testing |
| Optional local face and CLIP workers | Go ONNX inference, validate with trained models |
| Video playback and adaptive previews | Implemented, verify hardware acceleration and playback on the workstation |
| Future work | Richer face clustering, vector indexing at scale, Apple Photos import |

Keep discovery and EXIF indexing independent of optional ML. Preserve file paths, exact-copy identity and provenance when extending the catalogue. Test with temporary data before running a full reindex. Do not write to the Dropbox library or publish anything from the server.
