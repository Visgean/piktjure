package gallery

import (
	"encoding/binary"
	"image"
	"io"
	"os"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

func resize(dst *image.RGBA, src image.Image) {
	if dst.Rect.Size() == src.Bounds().Size() {
		draw.Draw(dst, dst.Rect, src, src.Bounds().Min, draw.Src)
		return
	}
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
}

func (m *media) readWebP(file *os.File) error {
	cfg, e := webp.DecodeConfig(file)
	if e != nil {
		return e
	}
	m.w, m.h = cfg.Width, cfg.Height
	if _, e = file.Seek(12, io.SeekStart); e != nil {
		return e
	}
	var header [8]byte
	for range 1024 {
		if _, e := io.ReadFull(file, header[:]); e != nil {
			break
		}
		size := int64(binary.LittleEndian.Uint32(header[4:]))
		kind := string(header[:4])
		skip := size + size%2
		if (kind == "EXIF" || kind == "ICCP") && size <= 4<<20 {
			data := make([]byte, size)
			if _, e = io.ReadFull(file, data); e != nil {
				return e
			}
			if kind == "EXIF" {
				m.raw = readExif(data)
			} else {
				m.profile = data
			}
			skip -= size
		}
		if _, e = file.Seek(skip, io.SeekCurrent); e != nil {
			return e
		}
	}
	return nil
}
