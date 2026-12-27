package gallery

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var words = regexp.MustCompile(`'s|'t|'re|'ve|'m|'ll|'d|[\p{L}]+|[\p{N}]|[^\s\p{L}\p{N}]+`)

// CLIP uses a reversible byte alphabet before applying its ranked BPE merges.
func byteAlphabet() [256]string {
	var chars [256]string
	next := rune(256)
	for i := range chars {
		if i >= 33 && i <= 126 || i >= 161 && i <= 172 || i >= 174 {
			chars[i] = string(rune(i))
		} else {
			chars[i] = string(next)
			next++
		}
	}
	return chars
}
func tokenize(label string, vocab map[string]int64, merges map[string]int) ([]int64, error) {
	chars := byteAlphabet()
	tokens := []string{"<|startoftext|>"}
	for _, word := range words.FindAllString(strings.ToLower(label), -1) {
		parts := make([]string, len(word))
		for i, b := range []byte(word) {
			parts[i] = chars[b]
		}
		parts[len(parts)-1] += "</w>"
		for len(parts) > 1 {
			best := math.MaxInt
			pair := ""
			for i := 0; i < len(parts)-1; i++ {
				k := parts[i] + " " + parts[i+1]
				if rank, ok := merges[k]; ok && rank < best {
					best, pair = rank, k
				}
			}
			if pair == "" {
				break
			}
			merged := parts[:0]
			for i := 0; i < len(parts); i++ {
				if i+1 < len(parts) && parts[i]+" "+parts[i+1] == pair {
					merged = append(merged, parts[i]+parts[i+1])
					i++
				} else {
					merged = append(merged, parts[i])
				}
			}
			parts = merged
		}
		tokens = append(tokens, parts...)
	}
	tokens = append(tokens, "<|endoftext|>")
	if len(tokens) > 77 {
		return nil, fmt.Errorf("CLIP prompt too long: %s", label)
	}
	ids := make([]int64, len(tokens))
	for i, k := range tokens {
		v, ok := vocab[k]
		if !ok {
			return nil, fmt.Errorf("unknown CLIP token %q", k)
		}
		ids[i] = v
	}
	return ids, nil
}
func (m *inference) loadPrompts(dir string) error {
	data, e := os.ReadFile(filepath.Join(dir, "clip/vocab.json"))
	if e != nil {
		return e
	}
	var vocab map[string]int64
	if e = json.Unmarshal(data, &vocab); e != nil {
		return e
	}
	data, e = os.ReadFile(filepath.Join(dir, "clip/merges.txt"))
	if e != nil {
		return e
	}
	merges := map[string]int{}
	for rank, line := range strings.Split(string(data), "\n") {
		merges[strings.TrimSpace(line)] = rank
	}
	data, e = os.ReadFile(filepath.Join(dir, "labels.txt"))
	if e != nil {
		return e
	}
	for _, s := range strings.Split(string(data), "\n") {
		label := strings.TrimSpace(s)
		if label == "" {
			continue
		}
		ids, e := tokenize(label, vocab, merges)
		if e != nil {
			return e
		}
		m.labels = append(m.labels, label)
		for i := range 77 {
			if i < len(ids) {
				m.tokens = append(m.tokens, ids[i])
				m.mask = append(m.mask, 1)
			} else {
				m.tokens = append(m.tokens, vocab["<|endoftext|>"])
				m.mask = append(m.mask, 0)
			}
		}
	}
	if len(m.labels) == 0 {
		return errors.New("empty labels.txt")
	}
	return nil
}
func topLabels(labels []string, logits []float32) []string {
	indices := make([]int, len(logits))
	for i := range indices {
		indices[i] = i
	}
	sort.SliceStable(indices, func(i, j int) bool { return logits[indices[i]] > logits[indices[j]] })
	peak := logits[indices[0]]
	var total float64
	for _, score := range logits {
		total += math.Exp(float64(score - peak))
	}
	var result []string
	for _, i := range indices[:min(3, len(indices))] {
		if math.Exp(float64(logits[i]-peak))/total >= 0.1 {
			result = append(result, labels[i])
		}
	}
	return result
}
