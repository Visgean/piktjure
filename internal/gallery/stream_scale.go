package gallery

import (
	"image"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
)

// Downsampling a 24 MP photo to 2048px with a full float64 intermediate
// needs about 250 MiB per worker. Keep just the horizontal rows that feed
// the current output row. The same Catmull-Rom kernel is used on both axes.
type taps struct {
	first   int
	weights []float32
}

func scaleTaps(src, dst int) ([]taps, int) {
	scale := float64(src) / float64(dst)
	support := 2 * scale
	result := make([]taps, dst)
	widest := 0
	for i := range result {
		center := (float64(i)+.5)*scale - .5
		lo := max(0, int(math.Ceil(center-support)))
		hi := min(src, int(math.Ceil(center+support)))
		weights := make([]float32, hi-lo)
		sum := float32(0)
		for j := range weights {
			weight := float32(xdraw.CatmullRom.At(math.Abs(float64(lo+j)-center) / scale))
			weights[j] = weight
			sum += weight
		}
		for j := range weights {
			weights[j] /= sum
		}
		result[i] = taps{lo, weights}
		widest = max(widest, len(weights))
	}
	return result, widest
}

func streamResize(dst *image.RGBA, src image.Image) {
	b := src.Bounds()
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	xs, _ := scaleTaps(b.Dx(), w)
	ys, capacity := scaleTaps(b.Dy(), h)
	input := image.NewRGBA(image.Rect(0, 0, b.Dx(), 1))
	stride := 4 * w
	buffer := make([]float32, stride*capacity)
	sum := make([]float32, stride)
	next := 0
	for y, t := range ys {
		clear(sum)
		for j, weight := range t.weights {
			sy := t.first + j
			i := (sy % capacity) * stride
			row := buffer[i : i+stride]
			if sy >= next {
				draw.Draw(input, input.Rect, src, b.Min.Add(image.Pt(0, sy)), draw.Src)
				for x, xt := range xs {
					var r, g, blue, a float32
					for k, f := range xt.weights {
						start := 4 * (xt.first + k)
						p := input.Pix[start : start+4]
						r += float32(p[0]) * f
						g += float32(p[1]) * f
						blue += float32(p[2]) * f
						a += float32(p[3]) * f
					}
					out := row[x*4 : x*4+4]
					out[0], out[1], out[2], out[3] = r, g, blue, a
				}
				next = sy + 1
			}
			for k, v := range row {
				sum[k] += weight * v
			}
		}
		out := dst.Pix[y*dst.Stride : y*dst.Stride+stride]
		for k := 0; k < stride; k += 4 {
			a := max(float32(0), min(float32(255), sum[k+3]))
			out[k+3] = byte(a + .5)
			for c := range 3 {
				out[k+c] = byte(max(float32(0), min(a, sum[k+c])) + .5)
			}
		}
	}
}
