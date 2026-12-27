package gallery

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TIFF tags are shared by JPEG APP1, PNG eXIf, WebP EXIF and HEIF Exif items.
// Keep unknown tags by number so the API doesn't discard unfamiliar fields.
var tags = map[uint16]string{
	0x100:  "ImageWidth",
	0x101:  "ImageLength",
	0x102:  "BitsPerSample",
	0x103:  "Compression",
	0x106:  "PhotometricInterpretation",
	0x10e:  "ImageDescription",
	0x10f:  "Make",
	0x110:  "Model",
	0x111:  "StripOffsets",
	0x112:  "Orientation",
	0x115:  "SamplesPerPixel",
	0x116:  "RowsPerStrip",
	0x117:  "StripByteCounts",
	0x11a:  "XResolution",
	0x11b:  "YResolution",
	0x11c:  "PlanarConfiguration",
	0x128:  "ResolutionUnit",
	0x131:  "Software",
	0x132:  "DateTime",
	0x13b:  "Artist",
	0x13e:  "WhitePoint",
	0x13f:  "PrimaryChromaticities",
	0x213:  "YCbCrPositioning",
	0x8298: "Copyright",
	0x829a: "ExposureTime",
	0x829d: "FNumber",
	0x8822: "ExposureProgram",
	0x8827: "ISOSpeedRatings",
	0x8830: "SensitivityType",
	0x8831: "StandardOutputSensitivity",
	0x8832: "RecommendedExposureIndex",
	0x8833: "ISOSpeed",
	0x9000: "ExifVersion",
	0x9003: "DateTimeOriginal",
	0x9004: "DateTimeDigitized",
	0x9010: "OffsetTime",
	0x9011: "OffsetTimeOriginal",
	0x9012: "OffsetTimeDigitized",
	0x9101: "ComponentsConfiguration",
	0x9102: "CompressedBitsPerPixel",
	0x9201: "ShutterSpeedValue",
	0x9202: "ApertureValue",
	0x9203: "BrightnessValue",
	0x9204: "ExposureBiasValue",
	0x9205: "MaxApertureValue",
	0x9206: "SubjectDistance",
	0x9207: "MeteringMode",
	0x9208: "LightSource",
	0x9209: "Flash",
	0x920a: "FocalLength",
	0x9214: "SubjectArea",
	0x927c: "MakerNote",
	0x9286: "UserComment",
	0x9290: "SubsecTime",
	0x9291: "SubsecTimeOriginal",
	0x9292: "SubsecTimeDigitized",
	0xa000: "FlashPixVersion",
	0xa001: "ColorSpace",
	0xa002: "ExifImageWidth",
	0xa003: "ExifImageHeight",
	0xa20e: "FocalPlaneXResolution",
	0xa20f: "FocalPlaneYResolution",
	0xa210: "FocalPlaneResolutionUnit",
	0xa217: "SensingMethod",
	0xa300: "FileSource",
	0xa301: "SceneType",
	0xa401: "CustomRendered",
	0xa402: "ExposureMode",
	0xa403: "WhiteBalance",
	0xa404: "DigitalZoomRatio",
	0xa405: "FocalLengthIn35mmFilm",
	0xa406: "SceneCaptureType",
	0xa407: "GainControl",
	0xa408: "Contrast",
	0xa409: "Saturation",
	0xa40a: "Sharpness",
	0xa40c: "SubjectDistanceRange",
	0xa420: "ImageUniqueID",
	0xa430: "CameraOwnerName",
	0xa431: "BodySerialNumber",
	0xa432: "LensSpecification",
	0xa433: "LensMake",
	0xa434: "LensModel",
	0xa435: "LensSerialNumber",
}
var gpsNames = []string{"GPSVersionID", "GPSLatitudeRef", "GPSLatitude", "GPSLongitudeRef", "GPSLongitude", "GPSAltitudeRef", "GPSAltitude", "GPSTimeStamp", "GPSSatellites", "GPSStatus", "GPSMeasureMode", "GPSDOP", "GPSSpeedRef", "GPSSpeed", "GPSTrackRef", "GPSTrack", "GPSImgDirectionRef", "GPSImgDirection", "GPSMapDatum", "GPSDestLatitudeRef", "GPSDestLatitude", "GPSDestLongitudeRef", "GPSDestLongitude", "GPSDestBearingRef", "GPSDestBearing", "GPSDestDistanceRef", "GPSDestDistance", "GPSProcessingMethod", "GPSAreaInformation", "GPSDateStamp", "GPSDifferential", "GPSHPositioningError"}

type tiff struct {
	data []byte
	binary.ByteOrder
	remaining int
}

func readExif(data []byte) row {
	data = bytes.TrimPrefix(data, []byte("Exif\x00\x00"))
	out := row{}
	if len(data) < 8 {
		return out
	}
	t := tiff{data: data, remaining: 1 << 20}
	switch string(data[:4]) {
	case "II*\x00":
		t.ByteOrder = binary.LittleEndian
	case "MM\x00*":
		t.ByteOrder = binary.BigEndian
	default:
		return out
	}
	t.directory(t.Uint32(data[4:]), out, false, true)
	return out
}
func (t *tiff) directory(offset uint32, out row, gps, root bool) {
	if offset < 8 || uint64(offset)+2 > uint64(len(t.data)) {
		return
	}
	data := t.data[offset:]
	count := min(int(t.Uint16(data)), (len(data)-2)/12, 1024)
	for i := range count {
		entry := data[2+i*12:][:12]
		id := t.Uint16(entry)
		if root && (id == 0x8769 || id == 0x8825) {
			sub := out
			if id == 0x8825 {
				sub = row{}
				out["GPSInfo"] = sub
			}
			t.directory(t.Uint32(entry[8:]), sub, id == 0x8825, false)
			continue
		}
		name := tags[id]
		if gps && int(id) < len(gpsNames) {
			name = gpsNames[id]
		}
		if name == "" {
			name = fmt.Sprintf("Tag0x%04X", id)
		}
		if v := t.value(entry); v != nil {
			out[name] = v
		}
	}
}
func (t *tiff) value(e []byte) any {
	sizes := [...]uint64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8}
	typ, n := t.Uint16(e[2:]), uint64(t.Uint32(e[4:]))
	if typ == 0 || int(typ) >= len(sizes) || n == 0 {
		return nil
	}
	size := sizes[typ] * n
	buf := e[8:]
	if size > 4 {
		start := uint64(t.Uint32(buf))
		if start+size > uint64(len(t.data)) {
			return nil
		}
		buf = t.data[start:]
	}
	if size > uint64(t.remaining) {
		return nil
	}
	t.remaining -= int(size)
	buf = buf[:size]
	if typ == 7 && size > 1024 {
		return fmt.Sprintf("<binary %d bytes>", size)
	}
	if typ == 2 || typ == 7 {
		return strings.Trim(string(buf), " \x00")
	}
	if n > 4096 {
		return nil
	}
	one := func(b []byte) any {
		switch typ {
		case 1:
			return b[0]
		case 3:
			return t.Uint16(b)
		case 4:
			return t.Uint32(b)
		case 5, 10:
			a, d := t.Uint32(b), t.Uint32(b[4:])
			if d == 0 {
				return nil
			}
			if typ == 10 {
				return float64(int32(a)) / float64(int32(d))
			}
			return float64(a) / float64(d)
		case 6:
			return int8(b[0])
		case 8:
			return int16(t.Uint16(b))
		case 9:
			return int32(t.Uint32(b))
		case 11, 12:
			var v float64
			if typ == 11 {
				v = float64(math.Float32frombits(t.Uint32(b)))
			} else {
				v = math.Float64frombits(t.Uint64(b))
			}
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				return v
			}
		}
		return nil
	}
	if n == 1 {
		return one(buf)
	}
	values := make([]any, n)
	for i := range values {
		values[i] = one(buf[uint64(i)*sizes[typ]:])
	}
	return values
}
func numeric(x any) any {
	if a, ok := x.([]any); ok && len(a) > 0 {
		x = a[0]
	}
	f, e := strconv.ParseFloat(fmt.Sprint(x), 64)
	if e != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return f
}
func coordinate(gps row, key string, limit float64) any {
	parts := list(gps[key])
	if len(parts) != 3 {
		return nil
	}
	var result float64
	for i, v := range parts {
		n, ok := numeric(v).(float64)
		if !ok || n < 0 || i > 0 && n >= 60 {
			return nil
		}
		result += n / math.Pow(60, float64(i))
	}
	if result > limit {
		return nil
	}
	switch gps.str(key + "Ref") {
	case "S", "W":
		return -result
	case "N", "E":
		return result
	}
	return nil
}

var lensPrefix = regexp.MustCompile(`(?i)^(?:Fujifilm )?(?:Fujinon )?`)

func metadata(raw row, w, h int) (row, error) {
	var taken, source any
	for _, key := range []string{"DateTimeOriginal", "DateTimeDigitized", "DateTime"} {
		s := raw.str(key)
		if len(s) < 19 {
			continue
		}
		if d, e := time.Parse("2006:01:02 15:04:05", s[:19]); e == nil {
			taken, source = d.Format("2006-01-02T15:04:05"), key
			break
		}
	}
	gps, _ := raw["GPSInfo"].(row)
	lens := raw.str("LensModel")
	if lens == "" {
		lens = raw.str("Lens")
	}
	exif, e := json.Marshal(raw)
	if e != nil {
		return nil, e
	}
	return row{"taken": taken, "source": source, "make": raw.str("Make"), "camera": raw.str("Model"), "lens": strings.TrimSpace(lensPrefix.ReplaceAllString(lens, "")), "iso": numeric(raw["ISOSpeedRatings"]), "focal": numeric(raw["FocalLength"]), "aperture": numeric(raw["FNumber"]), "shutter": numeric(raw["ExposureTime"]), "width": w, "height": h, "lat": coordinate(gps, "GPSLatitude", 90), "lon": coordinate(gps, "GPSLongitude", 180), "exif": string(exif)}, nil
}
