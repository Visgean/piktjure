package gallery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// The codec gets one already-open file. Restrict demuxers to local media,
// excluding playlists, network protocols and image sequences.
const movieInput = "/proc/self/fd/3"

var movieOptions = []string{"-protocol_whitelist", "file", "-format_whitelist", "mov,matroska,webm,avi,mpegts,mpeg,3gp,3g2,mj2,mp4,m4a"}

func codec(ctx context.Context, file *os.File, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.ExtraFiles = []*os.File{file}
	out, e := cmd.Output()
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if failure, ok := e.(*exec.ExitError); ok {
			return nil, fmt.Errorf("%s: %.400s", program, strings.TrimSpace(string(failure.Stderr)))
		}
	}
	return out, e
}
func probeMovie(ctx context.Context, file *os.File) (*media, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := append([]string{"-v", "error", "-of", "json", "-show_entries", "stream=codec_type,codec_name,width,height,duration:stream_side_data=rotation:stream_tags=creation_time,rotate:stream_disposition=attached_pic:format=duration:format_tags"}, movieOptions...)
	data, e := codec(ctx, file, "ffprobe", append(args, movieInput)...)
	if e != nil {
		return nil, e
	}
	var probe struct {
		Format struct {
			Duration string
			Tags     map[string]string
		}
		Streams []struct {
			Type          string `json:"codec_type"`
			Codec         string `json:"codec_name"`
			Width, Height int
			Duration      string
			Tags          map[string]string
			Side          []struct{ Rotation int } `json:"side_data_list"`
			Disposition   struct {
				Cover int `json:"attached_pic"`
			}
		}
	}
	if e = json.Unmarshal(data, &probe); e != nil {
		return nil, e
	}
	m := &media{orientation: 1}
	tags := probe.Format.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	video, audio := "", ""
	duration := probe.Format.Duration
	for _, s := range probe.Streams {
		if s.Type == "audio" && audio == "" {
			audio = s.Codec
		}
		if s.Type != "video" || s.Disposition.Cover != 0 || video != "" {
			continue
		}
		video = s.Codec
		m.w, m.h = s.Width, s.Height
		if duration == "" {
			duration = s.Duration
		}
		if tags["creation_time"] == "" {
			tags["creation_time"] = s.Tags["creation_time"]
		}
		angle, _ := strconv.Atoi(s.Tags["rotate"])
		for _, d := range s.Side {
			if d.Rotation != 0 {
				angle = d.Rotation
			}
		}
		if angle%180 != 0 {
			m.w, m.h = m.h, m.w
		}
	}
	if video == "" || !validDimensions(m.w, m.h) {
		return nil, fmt.Errorf("missing or oversized video stream")
	}
	seconds, _ := strconv.ParseFloat(duration, 64)
	m.raw = movieTags(tags)
	m.raw["Duration"], m.raw["Codec"], m.raw["Audio"] = seconds, video, audio
	return m, nil
}
func movieArgs(gpu bool) []string {
	a := []string{"-nostdin", "-v", "error", "-y", "-threads", "2", "-filter_threads", "2"}
	if gpu {
		a = append(a, "-hwaccel", "cuda")
	}
	a = append(a, movieOptions...)
	return append(a, "-i", movieInput, "-map", "0:V:0")
}
func movieScale(edge int) string {
	return fmt.Sprintf("scale=w='min(iw,%d)':h='min(ih,%d)':force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1", edge, edge)
}
func (g *Gallery) movieGPU() bool {
	if !g.GPU || g.activity.idle.Load() {
		return false
	}
	_, e := os.Stat("/dev/nvidia0")
	return e == nil
}
func (g *Gallery) poster(ctx context.Context, file *os.File, edge int) (*media, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	for gpu := g.movieGPU(); ; gpu = false {
		args := append(movieArgs(gpu), "-vf", movieScale(edge)+",thumbnail=8", "-frames:v", "1", "-threads", "1", "-c:v", "mjpeg", "-q:v", "3", "-f", "image2pipe", "pipe:1")
		data, e := codec(ctx, file, "ffmpeg", args...)
		if e == nil {
			img, err := jpeg.Decode(bytes.NewReader(data))
			if err == nil {
				return &media{pixels: img, orientation: 1}, nil
			}
			e = err
		}
		if !gpu || ctx.Err() != nil {
			return nil, e
		}
	}
}
func (g *Gallery) encodeMovie(ctx context.Context, file *os.File, name string, edge int) error {
	temp, e := os.CreateTemp(g.Cache, ".encode-*.mp4")
	if e != nil {
		return e
	}
	defer os.Remove(temp.Name())
	if e = temp.Close(); e != nil {
		return e
	}
	for gpu := g.movieGPU(); ; gpu = false {
		args := append(movieArgs(gpu), "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1", "-vf", movieScale(edge), "-pix_fmt", "yuv420p")
		if gpu {
			args = append(args, "-c:v", "h264_nvenc", "-preset", "p4", "-cq", "24", "-b:v", "0")
		} else {
			args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-threads", "3")
		}
		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "128k", "-movflags", "+faststart", temp.Name())
		if _, e = codec(ctx, file, "ffmpeg", args...); e == nil {
			break
		}
		if !gpu || ctx.Err() != nil {
			return e
		}
	}
	if e = os.Rename(temp.Name(), name); e != nil {
		return e
	}
	return g.trimVariants()
}
