package gallery

/*
#cgo LDFLAGS: -ldl
#include "opencl.h"
*/
import "C"

import (
	_ "embed"
	"image"
	"image/draw"
	"log"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

//go:embed scale.cl
var scaleProgram string

type gpuScaler struct {
	mu                               sync.Mutex
	running                          sync.WaitGroup
	slots                            [C.scaler_slots]atomic.Bool
	active, peak                     atomic.Int32
	reserved                         atomic.Int64
	prepareNS, runNS                 atomic.Uint64
	completed, busy, skipped, failed atomic.Uint64
	device                           *C.scaler
	unavailable                      bool
	name                             atomic.Value
	idle                             *atomic.Bool
}

func (s *gpuScaler) status(enabled, idle bool) string {
	if !enabled || idle {
		return "CPU"
	}
	if name, ok := s.name.Load().(string); ok {
		return name
	}
	return "GPU auto"
}

func (s *gpuScaler) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running.Wait()
	s.reserved.Store(0)
	C.scaler_close(s.device)
	s.device = nil
	if !s.unavailable {
		s.name.Store("GPU auto")
	}
}

func (s *gpuScaler) counts() row {
	n := s.completed.Load()
	return row{"completed": n, "active": s.active.Load(), "peak": s.peak.Load(), "buffer_mb": s.reserved.Load() / 1000000,
		"prepare_ms": float64(s.prepareNS.Load()) / float64(max(n, 1)) / 1e6,
		"run_ms":     float64(s.runNS.Load()) / float64(max(n, 1)) / 1e6, "busy": s.busy.Load(), "skipped": s.skipped.Load(), "failed": s.failed.Load()}
}

func (s *gpuScaler) scale(dst *image.RGBA, src image.Image) bool {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := dst.Rect.Dx(), dst.Rect.Dy()
	// Small images are cheaper on the CPU. Bound upload and scratch space.
	if dw < 1 || dh < 1 || sw < dw || sh < dh || sw > 32768 || sh > 32768 || sw*sh < 1<<20 || sw*sh > 48000000 || dw*sh > 16000000 || dst.Stride != 4*dw || sw == dw && sh == dh {
		s.skipped.Add(1)
		return false
	}
	slot := -1
	for i := range s.slots {
		if s.slots[i].CompareAndSwap(false, true) {
			slot = i
			break
		}
	}
	if slot < 0 {
		s.busy.Add(1)
		return false
	}
	defer s.slots[slot].Store(false)
	if !s.begin() {
		s.skipped.Add(1)
		return false
	}
	ok := s.run(slot, dst, src, sw, sh, dw, dh)
	if !ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.unavailable {
			s.fallback("resize failed")
		}
	}
	return ok
}

// Only initialization and shutdown take the mutex. No worker takes it while
// counted in running, so idle shutdown can safely wait for outstanding reads.
func (s *gpuScaler) begin() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unavailable || s.idle != nil && s.idle.Load() {
		return false
	}
	if s.device == nil {
		source := C.CString(scaleProgram)
		s.device = C.scaler_open(source)
		C.free(unsafe.Pointer(source))
		if s.device == nil {
			return s.fallback("initialization failed")
		}
		if !s.verify() {
			return s.fallback("self-test failed")
		}
		q := &s.device.slots[0]
		s.reserved.Store(int64(q.sizes[0] + q.sizes[1] + q.sizes[2]))
		name := "OpenCL " + C.GoString(&s.device.name[0])
		s.name.Store(name)
		log.Print("Image resizing: ", name)
	}
	s.running.Add(1)
	return true
}

func (s *gpuScaler) run(slot int, dst *image.RGBA, src image.Image, sw, sh, dw, dh int) bool {
	defer s.running.Done()
	start := time.Now()
	pixels, ok := src.(*image.RGBA)
	if !ok || pixels.Stride != sw*4 {
		pixels = image.NewRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(pixels, pixels.Bounds(), src, src.Bounds().Min, draw.Src)
	}
	ready := time.Now()
	n := s.active.Add(1)
	defer s.active.Add(-1)
	for prev := s.peak.Load(); n > prev && !s.peak.CompareAndSwap(prev, n); prev = s.peak.Load() {
	}
	q := &s.device.slots[slot]
	before := q.sizes[0] + q.sizes[1] + q.sizes[2]
	if C.scaler_run(s.device, C.int(slot), unsafe.Pointer(&pixels.Pix[0]), unsafe.Pointer(&dst.Pix[0]), C.int(sw), C.int(sh), C.int(dw), C.int(dh)) == 0 {
		return false
	}
	s.reserved.Add(int64(q.sizes[0]+q.sizes[1]+q.sizes[2]) - int64(before))
	s.prepareNS.Add(uint64(ready.Sub(start)))
	s.runNS.Add(uint64(time.Since(ready)))
	s.completed.Add(1)
	return true
}

// Check real driver output against the CPU path before storing derivatives.
func (s *gpuScaler) verify() bool {
	src := image.NewRGBA(image.Rect(0, 0, 85, 53))
	for i := range src.Pix {
		if i%4 == 3 {
			src.Pix[i] = 255
		} else {
			src.Pix[i] = byte(i * 31)
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, 31, 23))
	ref := image.NewRGBA(dst.Rect)
	resize(ref, src)
	if C.scaler_run(s.device, 0, unsafe.Pointer(&src.Pix[0]), unsafe.Pointer(&dst.Pix[0]), 85, 53, 31, 23) == 0 {
		return false
	}
	for i, v := range ref.Pix {
		if diff := int(v) - int(dst.Pix[i]); diff > 2 || diff < -2 {
			return false
		}
	}
	return true
}

func (s *gpuScaler) fallback(reason string) bool {
	s.failed.Add(1)
	s.running.Wait()
	s.reserved.Store(0)
	C.scaler_close(s.device)
	s.device = nil
	s.unavailable = true
	s.name.Store("CPU (OpenCL " + reason + ")")
	log.Printf("OpenCL %s, using CPU image resizing", reason)
	return false
}
