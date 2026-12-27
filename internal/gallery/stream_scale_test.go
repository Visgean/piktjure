package gallery

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func testPattern(w, h int) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.SetRGBA(x, y, color.RGBA{byte(x * 5), byte(y * 7), byte(x * y), 255})
		}
	}
	return im
}
func compareScale(t *testing.T, src image.Image, got *image.RGBA, tolerance int) {
	t.Helper()
	ref := image.NewRGBA(got.Bounds())
	resize(ref, src)
	for i, b := range ref.Pix {
		d := int(b) - int(got.Pix[i])
		if d > tolerance || d < -tolerance {
			t.Fatalf("%T sample %d expected %d got %d", src, i, b, got.Pix[i])
		}
	}
}

func TestStreamResize(t *testing.T) {
	b := image.Rect(0, 0, 231, 347)
	jpg := image.NewYCbCr(b, image.YCbCrSubsampleRatio420)
	for i := range jpg.Y {
		jpg.Y[i] = byte(i * 9)
	}
	for i := range jpg.Cb {
		jpg.Cb[i] = byte(i * 33)
		jpg.Cr[i] = byte(i * 51)
	}
	png := image.NewNRGBA(b)
	for i := range png.Pix {
		png.Pix[i] = byte(i * 19)
	}
	for _, src := range []image.Image{jpg, png, testPattern(245, 400).SubImage(b.Add(image.Pt(3, 10)))} {
		for _, size := range []image.Point{{23, 35}, {133, 187}, {1, 1}, {225, 342}} {
			dst := image.NewRGBA(image.Rectangle{Max: size})
			streamResize(dst, src)
			compareScale(t, src, dst, 2)
		}
	}
}

func TestOpenCLOrCPU(t *testing.T) {
	src := testPattern(1300, 900)
	dst := image.NewRGBA(image.Rect(0, 0, 514, 356))
	var gpu gpuScaler
	defer gpu.release()
	if !gpu.scale(dst, src) {
		if !gpu.unavailable {
			t.Fatal("unexpected resize bypass")
		}
		streamResize(dst, src)
	}
	t.Log(gpu.status(true, false))
	compareScale(t, src, dst, 2)
}

func BenchmarkPreviewResize(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 6000, 4000), image.YCbCrSubsampleRatio420)
	dst := image.NewRGBA(image.Rect(0, 0, 2048, 1365))
	for _, test := range []struct {
		name  string
		scale func(*image.RGBA, image.Image)
	}{{"full", resize}, {"stream", streamResize}} {
		b.Run(test.name, func(b *testing.B) {
			for b.Loop() {
				test.scale(dst, src)
			}
		})
	}
	b.Run("opencl", func(b *testing.B) {
		var gpu gpuScaler
		defer gpu.release()
		// Warm up the driver, then include conversion and both transfers.
		if !gpu.scale(dst, src) {
			b.Skip(gpu.status(true, false))
		}
		for b.Loop() {
			if !gpu.scale(dst, src) {
				b.Fatal("GPU resize failed")
			}
		}
	})
}

func TestGPUAdmission(t *testing.T) {
	var gpu gpuScaler
	dst := image.NewRGBA(image.Rect(0, 0, 64, 64))
	src := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for i := range gpu.slots {
		gpu.slots[i].Store(true)
	}
	if gpu.scale(dst, src) || gpu.busy.Load() != 1 {
		t.Fatal("expected CPU overflow", gpu.counts())
	}
	gpu.slots[0].Store(false)
	if gpu.scale(dst, dst) || gpu.skipped.Load() != 1 {
		t.Fatal("small image attempted GPU", gpu.counts())
	}
}

func TestGPUConcurrentReuse(t *testing.T) {
	var gpu gpuScaler
	defer gpu.release()
	src := testPattern(1300, 900)
	dst := image.NewRGBA(image.Rect(0, 0, 514, 356))
	if !gpu.scale(dst, src) {
		t.Skip(gpu.status(true, false))
	}
	first := gpu.reserved.Load()
	if first <= 0 || !gpu.scale(dst, src) || gpu.reserved.Load() != first {
		t.Fatal("buffer capacity changed for identical frame")
	}
	results := make(chan *image.RGBA, 12)
	for range cap(results) {
		go func() {
			out := image.NewRGBA(dst.Rect)
			if !gpu.scale(out, src) {
				out = nil
			}
			results <- out
		}()
	}
	for range cap(results) {
		out := <-results
		if out == nil || !bytes.Equal(out.Pix, dst.Pix) {
			t.Error("concurrent resize mismatch")
		}
	}
	if gpu.reserved.Load() > 8000000000 || gpu.completed.Load() != 14 {
		t.Fatal(gpu.counts())
	}
	gpu.release()
	if gpu.reserved.Load() != 0 || gpu.device != nil {
		t.Fatal("buffers retained after release")
	}
}
