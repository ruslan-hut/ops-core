package paymentreq

import (
	"bytes"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png" // decoders for uploads

	_ "golang.org/x/image/webp"
)

// modelImageEdge is the longest side the model reads at full detail
// (high-resolution vision); a larger photo only costs more tokens.
const modelImageEdge = 2576

// modelImageBytes keeps an image under the API's 5 MB per image once it is
// Base64-encoded.
const modelImageBytes = 3_700_000

// downscale shrinks img so its longer side is edge pixels, averaging the
// source pixels each target pixel covers. A smaller image is returned as is.
func downscale(img image.Image, edge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= edge && h <= edge || w == 0 || h == 0 {
		return img
	}
	var nw, nh int
	if w >= h {
		nw, nh = edge, max(1, h*edge/w)
	} else {
		nw, nh = max(1, w*edge/h), edge
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := b.Min.Y+y*h/nh, b.Min.Y+max((y+1)*h/nh, y*h/nh+1)
		for x := 0; x < nw; x++ {
			x0, x1 := b.Min.X+x*w/nw, b.Min.X+max((x+1)*w/nw, x*w/nw+1)
			var r, g, bl, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, _ := img.At(sx, sy).RGBA()
					r, g, bl, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), 0xff})
		}
	}
	return out
}

// forModel returns a picture as the model should get it: the original when
// it is small enough, otherwise a JPEG no larger than the model reads.
func forModel(data []byte, mime string, img image.Image) ([]byte, string, error) {
	b := img.Bounds()
	if len(data) <= modelImageBytes && max(b.Dx(), b.Dy()) <= modelImageEdge && mime != "image/gif" {
		return data, mime, nil
	}
	small := downscale(img, modelImageEdge)
	for _, q := range []int{88, 75, 60} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, small, &jpeg.Options{Quality: q}); err != nil {
			return nil, "", err
		}
		if buf.Len() <= modelImageBytes {
			return buf.Bytes(), "image/jpeg", nil
		}
	}
	return nil, "", errImageTooLarge
}

// isImageMime reports the pictures the parser reads.
func isImageMime(m string) bool {
	switch m {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return true
	}
	return false
}
