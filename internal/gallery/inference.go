package gallery

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	ort "github.com/yalue/onnxruntime_go"
)

// The analysis queue has one worker. Sessions own their native resources for
// the lifetime of that worker and never run in a separate process.
type inference struct {
	ready                      bool
	detector, recognizer, clip *network
	labels                     []string
	tokens, mask               []int64
}
type network struct {
	session *ort.DynamicAdvancedSession
	input   []ort.InputOutputInfo
	outputs []string
}

func loadNetwork(path string) (*network, error) {
	in, out, e := ort.GetInputOutputInfo(path)
	if e != nil {
		return nil, e
	}
	if len(in) == 0 || len(out) == 0 {
		return nil, fmt.Errorf("empty network %s", path)
	}
	var inputs, outputs []string
	for _, i := range in {
		inputs = append(inputs, i.Name)
	}
	for _, o := range out {
		outputs = append(outputs, o.Name)
	}
	opts, e := ort.NewSessionOptions()
	if e != nil {
		return nil, e
	}
	defer opts.Destroy()
	if e = opts.SetIntraOpNumThreads(2); e != nil {
		return nil, e
	}
	session, e := ort.NewDynamicAdvancedSession(path, inputs, outputs, opts)
	if e != nil {
		return nil, e
	}
	return &network{session, in, outputs}, nil
}
func (m *inference) open(dir string) error {
	lib := os.Getenv("PIKTJURE_ONNX_LIBRARY")
	if lib == "" {
		lib = "libonnxruntime.so.1.23"
	}
	ort.SetSharedLibraryPath(lib)
	if e := ort.InitializeEnvironment(); e != nil {
		return fmt.Errorf("ONNX Runtime: %w", e)
	}
	m.ready = true
	var e error
	if _, e = os.Stat(filepath.Join(dir, "yunet.onnx")); e == nil {
		if m.detector, e = loadNetwork(filepath.Join(dir, "yunet.onnx")); e != nil {
			return e
		}
		if m.recognizer, e = loadNetwork(filepath.Join(dir, "sface.onnx")); e != nil {
			return e
		}
	}
	if _, e = os.Stat(filepath.Join(dir, "clip/model.onnx")); e == nil {
		if m.clip, e = loadNetwork(filepath.Join(dir, "clip/model.onnx")); e != nil {
			return e
		}
		if e = m.loadPrompts(dir); e != nil {
			return e
		}
	}
	if m.detector == nil && m.clip == nil {
		return errors.New("expected yunet.onnx and sface.onnx or clip/model.onnx")
	}
	return nil
}
func (m *inference) close() {
	if !m.ready {
		return
	}
	for _, n := range []*network{m.clip, m.recognizer, m.detector} {
		if n != nil {
			_ = n.session.Destroy()
		}
	}
	_ = ort.DestroyEnvironment()
	*m = inference{}
}
func (n *network) run(img *image.RGBA, mode string, m *inference) (map[string][]float32, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	data := make([]float32, w*h*3)
	means := [3]float32{0.48145466, 0.4578275, 0.40821073}
	std := [3]float32{0.26862954, 0.26130258, 0.27577711}
	for y := range h {
		for x := range w {
			offset := img.PixOffset(x, y)
			for c := range 3 {
				channel := c
				if mode == "yunet" {
					channel = 2 - c
				}
				v := float32(img.Pix[offset+channel])
				if mode == "clip" {
					v = (v/255 - means[c]) / std[c]
				}
				data[c*h*w+y*w+x] = v
			}
		}
	}
	input := make([]ort.Value, len(n.input))
	output := make([]ort.Value, len(n.outputs))
	defer func() {
		for _, values := range [][]ort.Value{input, output} {
			for _, v := range values {
				if v != nil {
					_ = v.Destroy()
				}
			}
		}
	}()
	for i, info := range n.input {
		if mode == "clip" && (info.Name == "input_ids" || info.Name == "attention_mask") {
			ids := m.tokens
			if info.Name == "attention_mask" {
				ids = m.mask
			}
			t, e := ort.NewTensor(ort.NewShape(int64(len(m.labels)), 77), ids)
			if e != nil {
				return nil, e
			}
			input[i] = t
		} else {
			t, e := ort.NewTensor(ort.NewShape(1, 3, int64(h), int64(w)), data)
			if e != nil {
				return nil, e
			}
			input[i] = t
		}
	}
	if e := n.session.Run(input, output); e != nil {
		return nil, fmt.Errorf("%s: %w", mode, e)
	}
	result := make(map[string][]float32)
	for i, key := range n.outputs {
		v, ok := output[i].(*ort.Tensor[float32])
		if !ok {
			return nil, fmt.Errorf("expected float tensor %s", key)
		}
		result[key] = append([]float32(nil), v.GetData()...)
	}
	return result, nil
}
func (m *inference) analyze(ctx context.Context, img *image.RGBA) (row, error) {
	if !m.ready {
		return nil, errors.New("analysis requires -models")
	}
	result := row{}
	if m.detector != nil {
		faces, e := m.faces(ctx, img)
		if e != nil {
			return nil, e
		}
		result["faces"] = faces
	}
	if m.clip != nil {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		input := image.NewRGBA(image.Rect(0, 0, 224, 224))
		w, h := img.Rect.Dx(), img.Rect.Dy()
		side := min(w, h)
		crop := image.Rect(0, 0, side, side).Add(image.Pt((w-side)/2, (h-side)/2))
		resize(input, img.SubImage(crop))
		out, e := m.clip.run(input, "clip", m)
		if e != nil {
			return nil, e
		}
		if len(out["image_embeds"]) == 0 || len(out["logits_per_image"]) != len(m.labels) {
			return nil, errors.New("expected CLIP image_embeds and logits_per_image")
		}
		result["embedding"] = out["image_embeds"]
		result["labels"] = strings.Join(topLabels(m.labels, out["logits_per_image"]), ", ")
	}
	return result, nil
}
