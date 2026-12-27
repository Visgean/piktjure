package gallery

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// All reads go through the already-open library root. Image decoders never
// receive a path that they could resolve independently after a Dropbox move.
type media struct {
	gpu               *gpuScaler
	source            io.ReadSeeker
	w, h, orientation int
	raw               row
	profile           []byte
	pixels            image.Image
}

const maxPixels = 120_000_000

func openMedia(file *os.File, pixels bool) (*media, error) {
	m := &media{source: file, raw: row{}, orientation: 1}
	switch strings.ToLower(filepath.Ext(file.Name())) {
	case ".raf", ".dng":
		data, e := io.ReadAll(io.LimitReader(file, 160<<20))
		if e != nil {
			return nil, e
		}
		// The largest embedded JPEG is the camera's rendered preview.
		original := data
		best := 0
		for i := 0; i < 32; i++ {
			offset := bytes.Index(data, []byte{0xff, 0xd8, 0xff})
			if offset < 0 {
				break
			}
			data = data[offset:]
			if cfg, e := jpeg.DecodeConfig(bytes.NewReader(data)); e == nil && cfg.Width*cfg.Height > best {
				best = cfg.Width * cfg.Height
				m.source = bytes.NewReader(data)
			}
			data = data[3:]
		}
		if best == 0 {
			if !strings.EqualFold(filepath.Ext(file.Name()), ".dng") {
				return nil, errors.New("no embedded JPEG preview")
			}
			if e = m.uncompressedDNG(original, pixels); e != nil {
				return nil, e
			}
		}
	case ".heic":
		if err := m.readHEIC(file, pixels); err != nil {
			return nil, err
		}
		return m, nil
	case ".webp":
		if err := m.readWebP(file); err != nil {
			return nil, err
		}
	}
	if m.w == 0 {
		cfg, format, e := image.DecodeConfig(m.source)
		if e != nil {
			return nil, e
		}
		m.w, m.h = cfg.Width, cfg.Height
		if _, e = m.source.Seek(0, io.SeekStart); e != nil {
			return nil, e
		}
		switch format {
		case "jpeg":
			m.jpegHeader()
		case "png":
			m.pngHeader()
		}
	}
	if !validDimensions(m.w, m.h) {
		return nil, fmt.Errorf("invalid or oversized image %dx%d", m.w, m.h)
	}
	if n, ok := numeric(m.raw["Orientation"]).(float64); ok && n >= 2 && n <= 8 {
		m.orientation = int(n)
		if n >= 5 {
			m.w, m.h = m.h, m.w
		}
	}
	return m, nil
}
func validDimensions(w, h int) bool { return w > 0 && h > 0 && w <= maxPixels/h }

func (m *media) jpegHeader() {
	r := bufio.NewReader(io.LimitReader(m.source, 16<<20))
	_, _ = r.Discard(2)
	var chunks [][]byte
	for {
		prefix, e := r.ReadByte()
		if e != nil || prefix != 0xff {
			break
		}
		kind, e := r.ReadByte()
		for kind == 0xff && e == nil {
			kind, e = r.ReadByte()
		}
		if e != nil || kind == 0xda || kind == 0xd9 {
			break
		}
		var size uint16
		if binary.Read(r, binary.BigEndian, &size) != nil || size < 2 {
			break
		}
		n := int(size) - 2
		if kind != 0xe1 && kind != 0xe2 {
			if _, e = r.Discard(n); e != nil {
				break
			}
			continue
		}
		buf := make([]byte, n)
		if _, e = io.ReadFull(r, buf); e != nil {
			break
		}
		if kind == 0xe1 && bytes.HasPrefix(buf, []byte("Exif\x00\x00")) {
			m.raw = readExif(buf)
		}
		if kind == 0xe2 && n > 14 && bytes.HasPrefix(buf, []byte("ICC_PROFILE\x00")) {
			index, total := int(buf[12]), int(buf[13])
			if chunks == nil {
				chunks = make([][]byte, total)
			}
			if index > 0 && index <= len(chunks) {
				chunks[index-1] = buf[14:]
			}
		}
	}
	for _, part := range chunks {
		if part == nil {
			return
		}
	}
	m.profile = bytes.Join(chunks, nil)
}
func (m *media) pngHeader() {
	var head [8]byte
	if _, e := io.ReadFull(m.source, head[:]); e != nil {
		return
	}
	for range 1024 {
		if _, e := io.ReadFull(m.source, head[:]); e != nil {
			return
		}
		size := int64(binary.BigEndian.Uint32(head[:4]))
		kind := string(head[4:])
		if kind == "IEND" {
			return
		}
		if (kind == "eXIf" || kind == "iCCP") && size <= 4<<20 {
			buf := make([]byte, size)
			if _, e := io.ReadFull(m.source, buf); e != nil {
				return
			}
			if kind == "eXIf" {
				m.raw = readExif(buf)
			} else if i := bytes.IndexByte(buf, 0); i >= 0 && i+2 < len(buf) {
				if z, e := zlib.NewReader(bytes.NewReader(buf[i+2:])); e == nil {
					m.profile, _ = io.ReadAll(io.LimitReader(z, 4<<20))
					z.Close()
				}
			}
			size = 0
		}
		if _, e := m.source.Seek(size+4, io.SeekCurrent); e != nil {
			return
		}
	}
}

func (m *media) render(ctx context.Context, limit int) (*image.RGBA, error) {
	src := m.pixels
	if src == nil {
		if _, e := m.source.Seek(0, io.SeekStart); e != nil {
			return nil, e
		}
		img, _, e := image.Decode(m.source)
		if e != nil {
			return nil, e
		}
		src = img
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	scale := math.Min(1, float64(limit)/float64(max(sw, sh)))
	w, h := max(1, int(math.Round(float64(sw)*scale))), max(1, int(math.Round(float64(sh)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if m.gpu == nil || !m.gpu.scale(dst, src) {
		if w*sh >= 512*1024 && sw <= 32768 && sh <= 32768 && (sw != w || sh != h) {
			streamResize(dst, src)
		} else {
			resize(dst, src)
		}
	}
	if len(m.profile) > 0 {
		toSRGB(dst, m.profile)
	}
	return orient(dst, m.orientation), ctx.Err()
}
func orient(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	bounds := src.Rect
	if o >= 5 {
		bounds = image.Rect(0, 0, h, w)
	}
	dst := image.NewRGBA(bounds)
	for y := range h {
		for x := range w {
			u, v := x, y
			switch o {
			case 2, 3, 7, 8:
				u = w - 1 - x
			}
			switch o {
			case 3, 4, 6, 7:
				v = h - 1 - y
			}
			if o >= 5 {
				u, v = v, u
			}
			dst.SetRGBA(u, v, src.RGBAAt(x, y))
		}
	}
	return dst
}
func (g *Gallery) writeJPEG(img image.Image, id, kind string) error {
	quality := 84
	if kind == "tiny" {
		quality = 60
	}
	if kind == "preview" {
		quality = 85
	}
	return g.jpegFile(img, g.cache(id, kind), quality)
}
func (g *Gallery) jpegFile(img image.Image, name string, quality int) error {
	tmp, e := os.CreateTemp(g.Cache, ".image-")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	e = jpeg.Encode(tmp, img, &jpeg.Options{Quality: quality})
	closeErr := tmp.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), name)
}
