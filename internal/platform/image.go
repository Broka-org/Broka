package platform

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
)

var decoders = make(chan struct{}, 3)

// Image accepts one bounded raster upload, drops metadata and re-encodes it.
// Logos preserve transparency. Article covers are served as JPEG.
func Image(ctx context.Context, r *http.Request, field string, logo bool) ([]byte, error) {
	if r.MultipartForm == nil || len(r.MultipartForm.File[field]) == 0 {
		return nil, nil
	}
	files := r.MultipartForm.File[field]
	bad := fmt.Errorf("invalid image")
	if len(files) != 1 || files[0].Size > 3<<20 {
		return nil, bad
	}
	f, e := files[0].Open()
	if e != nil {
		return nil, e
	}
	defer f.Close()
	cfg, kind, e := image.DecodeConfig(f)
	if e != nil || kind != "png" && kind != "jpeg" || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 8000000 {
		return nil, bad
	}
	if logo && (cfg.Width != cfg.Height || cfg.Width > 512 || cfg.Width < 32) {
		return nil, bad
	}
	select {
	case decoders <- struct{}{}:
		defer func() { <-decoders }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return nil, e
	}
	im, _, e := image.Decode(f)
	if e != nil {
		return nil, bad
	}
	var b bytes.Buffer
	if logo {
		e = png.Encode(&b, im)
	} else {
		e = jpeg.Encode(&b, im, &jpeg.Options{Quality: 88})
	}
	if e != nil || b.Len() > 4<<20 {
		return nil, bad
	}
	return b.Bytes(), nil
}
