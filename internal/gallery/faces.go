package gallery

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
)

type point struct{ x, y float64 }
type detection struct {
	x, y, w, h, score float64
	landmarks         [5]point
}

// YuNet's three feature maps encode offsets in units of their stride.
func detections(outputs map[string][]float32, width, height int) ([]detection, error) {
	var all []detection
	for _, stride := range []int{8, 16, 32} {
		suffix := fmt.Sprintf("_%d", stride)
		cls, obj := outputs["cls"+suffix], outputs["obj"+suffix]
		box, points := outputs["bbox"+suffix], outputs["kps"+suffix]
		cols := width / stride
		count := cols * (height / stride)
		if len(cls) != count || len(obj) != count || len(box) != 4*count || len(points) != 10*count {
			return nil, fmt.Errorf("unexpected YuNet output for stride %d", stride)
		}
		s := float64(stride)
		for i := range count {
			score := math.Sqrt(float64(max(0, min(1, cls[i]))) * float64(max(0, min(1, obj[i]))))
			if !(score >= 0.9) {
				continue
			}
			x, y := float64(i%cols), float64(i/cols)
			w, h := s*math.Exp(float64(box[4*i+2])), s*math.Exp(float64(box[4*i+3]))
			d := detection{x: (x+float64(box[4*i]))*s - w/2, y: (y+float64(box[4*i+1]))*s - h/2, w: w, h: h, score: score}
			for j := range d.landmarks {
				d.landmarks[j] = point{(x + float64(points[i*10+2*j])) * s, (y + float64(points[i*10+2*j+1])) * s}
			}
			all = append(all, d)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].score > all[j].score })
	var kept []detection
next:
	for _, d := range all {
		for _, p := range kept {
			overlap := max(0, min(d.x+d.w, p.x+p.w)-max(d.x, p.x)) * max(0, min(d.y+d.h, p.y+p.h)-max(d.y, p.y))
			if overlap > .3*(p.w*p.h+d.w*d.h-overlap) {
				continue next
			}
		}
		kept = append(kept, d)
	}
	return kept, nil
}

// Fit the inverse similarity transform from the five canonical 112px
// SFace landmarks to the detected eyes, nose and corners of the mouth.
func alignFace(src *image.RGBA, landmarks [5]point) *image.RGBA {
	template := [5]point{{38.2946, 51.6963}, {73.5318, 51.5014}, {56.0252, 71.7366}, {41.5493, 92.3655}, {70.7299, 92.2041}}
	var u, v, x, y float64
	for i, p := range template {
		u += p.x / 5
		v += p.y / 5
		x += landmarks[i].x / 5
		y += landmarks[i].y / 5
	}
	var a, b, den float64
	for i, p := range template {
		du, dv := p.x-u, p.y-v
		dx, dy := landmarks[i].x-x, landmarks[i].y-y
		a += du*dx + dv*dy
		b += du*dy - dv*dx
		den += du*du + dv*dv
	}
	a /= den
	b /= den
	dst := image.NewRGBA(image.Rect(0, 0, 112, 112))
	for j := range 112 {
		for i := range 112 {
			du, dv := float64(i)-u, float64(j)-v
			sx, sy := x+a*du-b*dv, y+b*du+a*dv
			ix, iy := int(math.Floor(sx)), int(math.Floor(sy))
			fx, fy := sx-float64(ix), sy-float64(iy)
			c00, c10, c01, c11 := src.RGBAAt(ix, iy), src.RGBAAt(ix+1, iy), src.RGBAAt(ix, iy+1), src.RGBAAt(ix+1, iy+1)
			mix := func(r, s, t, z byte) byte {
				return byte(math.Round((1-fy)*((1-fx)*float64(r)+fx*float64(s)) + fy*((1-fx)*float64(t)+fx*float64(z))))
			}
			dst.SetRGBA(i, j, color.RGBA{R: mix(c00.R, c10.R, c01.R, c11.R), G: mix(c00.G, c10.G, c01.G, c11.G), B: mix(c00.B, c10.B, c01.B, c11.B), A: 255})
		}
	}
	return dst
}

func (m *inference) faces(ctx context.Context, img *image.RGBA) ([]any, error) {
	dim := m.detector.input[0].Dimensions
	if len(dim) != 4 {
		return nil, errors.New("invalid YuNet input")
	}
	w, h := int(dim[3]), int(dim[2])
	if w < 1 || h < 1 {
		w, h = 640, 640
	}
	if w > 4096 || h > 4096 {
		return nil, errors.New("oversized YuNet input")
	}
	scale := min(float64(w)/float64(img.Rect.Dx()), float64(h)/float64(img.Rect.Dy()))
	nw, nh := max(1, int(math.Round(float64(img.Rect.Dx())*scale))), max(1, int(math.Round(float64(img.Rect.Dy())*scale)))
	input := image.NewRGBA(image.Rect(0, 0, w, h))
	resize(input.SubImage(image.Rect(0, 0, nw, nh)).(*image.RGBA), img)
	out, e := m.detector.run(input, "yunet", m)
	if e != nil {
		return nil, e
	}
	found, e := detections(out, w, h)
	if e != nil {
		return nil, e
	}
	result := []any{}
	for _, d := range found {
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		if d.x >= float64(nw) || d.y >= float64(nh) {
			continue
		}
		for i, p := range d.landmarks {
			d.landmarks[i] = point{p.x / scale, p.y / scale}
		}
		features, e := m.recognizer.run(alignFace(img, d.landmarks), "sface", m)
		if e != nil {
			return nil, e
		}
		vector := features[m.recognizer.outputs[0]]
		if len(vector) == 0 {
			return nil, errors.New("empty SFace embedding")
		}
		box := []float64{d.x / float64(nw), d.y / float64(nh), d.w / float64(nw), d.h / float64(nh)}
		result = append(result, map[string]any{"box": box, "embedding": vector})
	}
	return result, nil
}
