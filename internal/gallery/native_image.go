package gallery

/*
#cgo LDFLAGS: -lheif -llcms2
#include <libheif/heif.h>
#include <lcms2.h>
#include <stdlib.h>

// Convert RGB profiles in place. Grayscale/CMYK pixels have already been
// converted by the Go decoder and cannot use the original input profile here.
static void convert_rgb(void *data, unsigned int size, void *pixels, unsigned int count) {
 cmsHPROFILE input = cmsOpenProfileFromMem(data,size);
 if (!input) return;
 if (cmsGetColorSpace(input)==cmsSigRgbData) {
  cmsHPROFILE output=cmsCreate_sRGBProfile();
  if (output) {
   cmsHTRANSFORM transform=cmsCreateTransform(input,TYPE_RGBA_8,output,TYPE_RGBA_8,INTENT_PERCEPTUAL,cmsFLAGS_COPY_ALPHA);
   if (transform) {
    cmsDoTransform(transform,pixels,pixels,count);
    cmsDeleteTransform(transform);
   }
   cmsCloseProfile(output);
  }
 }
 cmsCloseProfile(input);
}
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"os"
	"unsafe"
)

func toSRGB(img *image.RGBA, profile []byte) {
	C.convert_rgb(unsafe.Pointer(&profile[0]), C.uint(len(profile)), unsafe.Pointer(&img.Pix[0]), C.uint(len(img.Pix)/4))
}
func heifError(e C.struct_heif_error) error {
	if e.code == C.heif_error_Ok {
		return nil
	}
	return fmt.Errorf("HEIC: %s", C.GoString(e.message))
}
func (m *media) readHEIC(file *os.File, pixels bool) error {
	ctx := C.heif_context_alloc()
	if ctx == nil {
		return errors.New("HEIC context allocation failed")
	}
	defer C.heif_context_free(ctx)
	// Reopen the already validated descriptor, never a path from the catalogue.
	path := C.CString(fmt.Sprintf("/proc/self/fd/%d", file.Fd()))
	defer C.free(unsafe.Pointer(path))
	if e := heifError(C.heif_context_read_from_file(ctx, path, nil)); e != nil {
		return e
	}
	var handle *C.struct_heif_image_handle
	if e := heifError(C.heif_context_get_primary_image_handle(ctx, &handle)); e != nil {
		return e
	}
	defer C.heif_image_handle_release(handle)
	m.w, m.h = int(C.heif_image_handle_get_width(handle)), int(C.heif_image_handle_get_height(handle))
	if !validDimensions(m.w, m.h) {
		return errors.New("invalid HEIC dimensions")
	}
	kind := C.CString("Exif")
	defer C.free(unsafe.Pointer(kind))
	var id C.heif_item_id
	if C.heif_image_handle_get_list_of_metadata_block_IDs(handle, kind, &id, 1) > 0 {
		n := C.heif_image_handle_get_metadata_size(handle, id)
		if n > 4 && n <= 4<<20 {
			buf := make([]byte, n)
			if e := heifError(C.heif_image_handle_get_metadata(handle, id, unsafe.Pointer(&buf[0]))); e == nil {
				start := 4 + int(binary.BigEndian.Uint32(buf))
				if start < len(buf) {
					m.raw = readExif(buf[start:])
				}
			}
		}
	}
	if !pixels {
		return nil
	}
	// libheif applies the item's rotation and mirror transformations.
	var img *C.struct_heif_image
	if e := heifError(C.heif_decode_image(handle, &img, C.heif_colorspace_RGB, C.heif_chroma_interleaved_RGBA, nil)); e != nil {
		return e
	}
	defer C.heif_image_release(img)
	var stride C.int
	plane := C.heif_image_get_plane_readonly(img, C.heif_channel_interleaved, &stride)
	if plane == nil || int(stride) < 4*m.w || int(C.heif_image_get_height(img, C.heif_channel_interleaved)) < m.h {
		return errors.New("invalid HEIC pixel buffer")
	}
	rgba := image.NewRGBA(image.Rect(0, 0, m.w, m.h))
	for y := range m.h {
		src := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(plane), y*int(stride))), m.w*4)
		copy(rgba.Pix[y*rgba.Stride:], src)
	}
	m.pixels = rgba
	return nil
}
