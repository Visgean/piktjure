package gallery

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"strings"
)

// Only reuse indexed metadata for the exact file generation. Never open
// inbox files on list, even when the date or video duration is missing.
func (g *Gallery) reviewHints(items []row) error {
	for len(items) > 0 {
		batch := items[:min(400, len(items))]
		items = items[len(batch):]
		args := make([]any, len(batch))
		for i, item := range batch {
			args[i] = item["stamp"]
		}
		rows, err := g.read.query(`SELECT f.stamp,a.taken,a.source,a.width,a.height,a.screenshot_exif,v.duration
    FROM files f JOIN assets a ON a.id=f.asset LEFT JOIN videos v ON v.asset=a.id
    WHERE f.stamp IN (`+strings.Repeat("?,", len(args)-1)+"?)", args...)
		if err != nil {
			return err
		}
		hints := map[string]row{}
		for _, r := range rows {
			hints[r.str("stamp")] = r
		}
		for _, item := range batch {
			hint := hints[item.str("stamp")]
			if hint == nil {
				continue
			}
			for _, k := range []string{"width", "height", "duration"} {
				if hint[k] != nil {
					item[k] = hint[k]
				}
			}
			if hint["taken"] != nil && hint.str("source") != "filename" {
				item["taken"], item["source"] = hint["taken"], hint["source"]
			}
			if hint.num("screenshot_exif") == 1 {
				item["screenshot"] = 1
			}
		}
	}
	return nil
}

func (g *Gallery) reviewCache(stamp string) string {
	return g.cache(fmt.Sprintf("review-%x", sha256.Sum256([]byte(stamp))), "360")
}
func reviewHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=600, must-revalidate")
	w.Header().Add("Vary", "Cookie")
}
func serveReviewCache(w http.ResponseWriter, name string) bool {
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return false
	}
	reviewHeaders(w)
	_, _ = io.Copy(w, f)
	return true
}
func (g *Gallery) sendReviewThumb(w http.ResponseWriter, name string, img image.Image, quality int) error {
	if g.jpegFile(img, name, quality) == nil && serveReviewCache(w, name) {
		return nil
	}
	// Disk cache failure must not prevent interactive review.
	reviewHeaders(w)
	return jpeg.Encode(w, img, &jpeg.Options{Quality: quality})
}

// Read only a bounded JPEG header. Never return the outer image, scan
// arbitrary pixel data for markers or invoke a pixel decoder.
func embeddedReviewJPEG(f *os.File) []byte {
	r := io.LimitReader(f, 1<<20)
	var marker [2]byte
	if _, e := io.ReadFull(r, marker[:]); e != nil || marker != [2]byte{0xff, 0xd8} {
		return nil
	}
	for range 128 {
		var h [4]byte
		if _, e := io.ReadFull(r, h[:]); e != nil || h[0] != 0xff || h[1] == 0xda || h[1] == 0xd9 {
			return nil
		}
		n := int(binary.BigEndian.Uint16(h[2:])) - 2
		if n < 0 {
			return nil
		}
		if h[1] != 0xe1 {
			if _, e := io.CopyN(io.Discard, r, int64(n)); e != nil {
				return nil
			}
			continue
		}
		data := make([]byte, n)
		if _, e := io.ReadFull(r, data); e != nil {
			return nil
		}
		if bytes.HasPrefix(data, []byte("Exif\x00\x00")) {
			return exifThumbnail(data[6:])
		}
	}
	return nil
}

// IFD1 points to a separate JPEG inside the APP1 segment.
func exifThumbnail(data []byte) []byte {
	if len(data) < 8 {
		return nil
	}
	var order binary.ByteOrder
	switch string(data[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return nil
	}
	offset := uint64(order.Uint32(data[4:]))
	for i := 0; i < 2; i++ {
		if offset < 8 || offset+2 > uint64(len(data)) {
			return nil
		}
		count := uint64(order.Uint16(data[offset:]))
		end := offset + 2 + count*12
		if end > uint64(len(data)) {
			return nil
		}
		if i == 0 {
			if end+4 > uint64(len(data)) {
				return nil
			}
			offset = uint64(order.Uint32(data[end:]))
			continue
		}
		var start, size uint64
		for pos := offset + 2; pos < end; pos += 12 {
			entry := data[pos:]
			if order.Uint16(entry[2:]) != 4 || order.Uint32(entry[4:]) != 1 {
				continue
			}
			switch order.Uint16(entry) {
			case 0x201:
				start = uint64(order.Uint32(entry[8:]))
			case 0x202:
				size = uint64(order.Uint32(entry[8:]))
			}
		}
		if start < 8 || size < 4 || start+size > uint64(len(data)) {
			return nil
		}
		img := data[start : start+size]
		if !bytes.HasSuffix(img, []byte{0xff, 0xd9}) {
			return nil
		}
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(img)); err == nil && validDimensions(cfg.Width, cfg.Height) {
			return img
		}
	}
	return nil
}
