package gallery

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"math"
)

func numbers(v any) []float64 {
	a := list(v)
	if a == nil {
		a = []any{v}
	}
	values := make([]float64, len(a))
	for i, x := range a {
		n, ok := numeric(x).(float64)
		if !ok {
			return nil
		}
		values[i] = n
	}
	return values
}

// Some phones save a 16-bit uncompressed Bayer mosaic without a JPEG.
// Build a display preview from each 2x2 cell. This leaves the RAW untouched.
func (m *media) uncompressedDNG(data []byte, pixels bool) error {
	raw := readExif(data)
	invalid := errors.New("unsupported DNG mosaic or missing JPEG preview")
	w, h := int(rawUint(raw["ImageWidth"])), int(rawUint(raw["ImageLength"]))
	if !validDimensions(w, h) || w < 2 || h < 2 || rawUint(raw["BitsPerSample"]) != 16 || rawUint(raw["Compression"]) != 1 || rawUint(raw["PhotometricInterpretation"]) != 32803 {
		return invalid
	}
	m.w, m.h, m.raw = w, h, raw
	if !pixels {
		return nil
	}
	offsets := numbers(raw["StripOffsets"])
	rows := int(rawUint(raw["RowsPerStrip"]))
	pattern := numbers(raw["Tag0x828E"])
	black := numbers(raw["Tag0xC61A"])
	white := float64(rawUint(raw["Tag0xC61D"]))
	neutral := numbers(raw["Tag0xC628"])
	if len(pattern) != 4 || rows < 1 || len(offsets) < (h+rows-1)/rows || white <= 0 {
		return invalid
	}
	var counts [3]int
	for _, c := range pattern {
		if c < 0 || c > 2 {
			return invalid
		}
		counts[int(c)]++
	}
	if counts != [3]int{1, 2, 1} {
		return invalid
	}
	if len(black) == 0 {
		black = []float64{0}
	}
	if len(neutral) != 3 {
		neutral = []float64{1, 1, 1}
	}
	var order binary.ByteOrder = binary.LittleEndian
	if data[0] == 'M' {
		order = binary.BigEndian
	}
	lines := make([][]byte, h)
	for y := range h {
		start := int(offsets[y/rows]) + y%rows*w*2
		if start < 0 || start > len(data)-w*2 {
			return invalid
		}
		lines[y] = data[start : start+w*2]
	}
	img := image.NewRGBA(image.Rect(0, 0, w/2, h/2))
	var gamma [4096]byte
	for i := range gamma {
		gamma[i] = byte(math.Round(255 * math.Pow(float64(i)/4095, 1/2.2)))
	}
	for y := range h / 2 {
		for x := range w / 2 {
			var rgb [3]float64
			for i, c := range pattern {
				n := float64(order.Uint16(lines[y*2+i/2][x*4+2*(i%2):]))
				base := black[i%len(black)]
				rgb[int(c)] += (n - base) / max(1, white-base)
			}
			var p [3]byte
			for i, v := range rgb {
				p[i] = gamma[int(max(0, min(4095, v*4095/(max(.01, neutral[i])*float64(counts[i])))))]
			}
			img.SetRGBA(x, y, color.RGBA{R: p[0], G: p[1], B: p[2], A: 255})
		}
	}
	m.pixels = img
	return nil
}
func rawUint(v any) uint32 {
	if n, ok := numeric(v).(float64); ok && n >= 0 && n <= math.MaxUint32 {
		return uint32(n)
	}
	return 0
}
