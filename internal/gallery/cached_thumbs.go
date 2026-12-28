package gallery

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"strconv"
)

// Use the same opaque validator for the manifest, individual file and batch.
func derivativeTag(info os.FileInfo) string {
	return fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size())
}

func (g *Gallery) cachedRows(r *http.Request, manifest bool) ([]row, error) {
	q := r.URL.Query()
	var rows []row
	var err error
	if manifest {
		var after int64
		if q.Has("after") {
			after, err = strconv.ParseInt(q.Get("after"), 10, 64)
			if err != nil || after < 0 {
				return nil, errors.New("invalid after cursor")
			}
		}
		rows, err = g.read.query(`SELECT a.id,a.hash FROM assets a WHERE a.id>?
 AND EXISTS(SELECT 1 FROM files WHERE asset=a.id AND active=1)
 ORDER BY a.id LIMIT ?`, after, intParam(q, "limit", 2000, 1, 2000))
	} else {
		rows, err = g.photos(q)
	}
	if err != nil {
		return nil, err
	}
	for _, item := range rows {
		if err = r.Context().Err(); err != nil {
			return nil, err
		}
		id := item.str("id")
		if info, e := os.Stat(g.cache(id, "thumb")); e == nil && info.Mode().IsRegular() && info.Size() > 0 {
			item["thumb_etag"] = derivativeTag(info)
		}
		if !manifest {
			if data, e := os.ReadFile(g.cache(id, "tiny")); e == nil && len(data) > 0 {
				item["tiny"] = data
			}
		}
	}
	return rows, nil
}

type thumbRequest struct {
	ID   int64  `json:"id"`
	ETag string `json:"etag,omitempty"`
}

// Finish all input validation and release the SQLite reader before streaming.
func (g *Gallery) cachedThumbs(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Items []thumbRequest `json:"items"`
	}
	if err := decodeNative(http.MaxBytesReader(w, r.Body, 1<<20), &req); err != nil {
		return err
	}
	if len(req.Items) < 1 || len(req.Items) > 500 {
		return errors.New("expected 1 to 500 items")
	}
	ids := make([]int64, len(req.Items))
	for i, item := range req.Items {
		if item.ID <= 0 || len(item.ETag) > 128 {
			return errors.New("invalid thumbnail id or etag")
		}
		ids[i] = item.ID
	}
	data, _ := json.Marshal(ids)
	rows, err := g.read.query(`SELECT DISTINCT asset FROM files WHERE active=1 AND asset IN (SELECT value FROM json_each(?))`, string(data))
	if err != nil {
		return err
	}
	active := make(map[int64]bool, len(rows))
	for _, row := range rows {
		active[row.num("asset")] = true
	}
	writer := multipart.NewWriter(w)
	w.Header().Set("Content-Type", "multipart/mixed; boundary="+writer.Boundary())
	buf := make([]byte, 32<<10)
	for _, item := range req.Items {
		if r.Context().Err() != nil {
			return nil
		}
		if err := g.writeThumbPart(writer, item, active[item.ID], buf); err != nil {
			// Leave the stream incomplete on a transport or mid-file error. A
			// client can retry without treating a truncated part as a successful hit.
			return nil
		}
	}
	_ = writer.Close()
	return nil
}

func (g *Gallery) writeThumbPart(writer *multipart.Writer, item thumbRequest, active bool, buf []byte) error {
	id := strconv.FormatInt(item.ID, 10)
	h := make(textproto.MIMEHeader)
	h.Set("X-Photo-ID", id)
	h.Set("X-Status", "404")
	h.Set("Content-Length", "0")
	var src *io.LimitedReader
	if active {
		if file, err := os.Open(g.cache(id, "thumb")); err == nil {
			defer file.Close()
			if info, err := file.Stat(); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				tag := derivativeTag(info)
				h.Set("ETag", tag)
				if tag == item.ETag {
					h.Set("X-Status", "304")
				} else {
					h.Set("X-Status", "200")
					h.Set("Content-Type", "image/jpeg")
					h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
					src = &io.LimitedReader{R: file, N: info.Size()}
				}
			}
		}
	}
	part, err := writer.CreatePart(h)
	if err != nil || src == nil {
		return err
	}
	_, err = io.CopyBuffer(part, src, buf)
	if err == nil && src.N != 0 {
		return io.ErrUnexpectedEOF
	}
	return err
}
