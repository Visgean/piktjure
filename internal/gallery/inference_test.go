package gallery

import (
	"context"
	"image"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCLIPPrompts(t *testing.T) {
	ids, e := tokenize("Cat", map[string]int64{"<|startoftext|>": 1, "<|endoftext|>": 2, "cat</w>": 3}, map[string]int{"c a": 0, "ca t</w>": 1})
	must(t, e)
	if !slices.Equal(ids, []int64{1, 3, 2}) {
		t.Fatal(ids)
	}
	if labels := topLabels([]string{"sky", "dog", "cat"}, []float32{-10, 2, 3}); !slices.Equal(labels, []string{"cat", "dog"}) {
		t.Fatal(labels)
	}
}
func TestYuNet(t *testing.T) {
	out := map[string][]float32{}
	for _, stride := range []string{"8", "16", "32"} {
		cells := map[string]int{"8": 16, "16": 4, "32": 1}[stride]
		for k, n := range map[string]int{"cls": 1, "obj": 1, "bbox": 4, "kps": 10} {
			out[k+"_"+stride] = make([]float32, cells*n)
		}
	}
	for i := range 2 {
		out["cls_8"][i] = 1
		out["obj_8"][i] = 1
		out["bbox_8"][4*i] = float32(1 - i)
		out["bbox_8"][4*i+1] = 1
	}
	found, e := detections(out, 32, 32)
	must(t, e)
	if len(found) != 1 || found[0].x != 4 || found[0].w != 8 {
		t.Fatal(found)
	}
	delete(out, "obj_8")
	if _, e = detections(out, 32, 32); e == nil {
		t.Fatal("missing output accepted")
	}
}
func TestLocalInference(t *testing.T) {
	dir := os.Getenv("PIKTJURE_TEST_MODELS")
	if dir == "" {
		t.Skip("set PIKTJURE_TEST_MODELS to test local ONNX models")
	}
	var m inference
	defer m.close()
	must(t, m.open(dir))
	_, e := m.analyze(context.Background(), image.NewRGBA(image.Rect(0, 0, 500, 450)))
	must(t, e)
}
func TestRuntime(t *testing.T) {
	if os.Getenv("PIKTJURE_TEST_RUNTIME") == "" {
		t.Skip("set PIKTJURE_TEST_RUNTIME to check native runtime loading")
	}
	var m inference
	defer m.close()
	e := m.open(t.TempDir())
	if e == nil || !strings.Contains(e.Error(), "expected yunet") {
		t.Fatal(e)
	}
}
