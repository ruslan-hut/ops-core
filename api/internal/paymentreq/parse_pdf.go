package paymentreq

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/ledongthuc/pdf"
)

// Bounds on what is read out of one PDF: an invoice is a page or a few, so
// anything past these is not worth the time.
const (
	maxPDFPages    = 20
	maxPDFImages   = 40
	maxImageSide   = 1 << 15
	maxImagePixels = 40_000_000
	// maxPDFPixels is the budget of all pictures of one PDF together: they
	// are held until the QR search is done.
	maxPDFPixels   = 60_000_000
	maxImageStream = 32 << 20
	maxPDFText     = 1 << 20
)

// pdfDoc is what the parser takes from a PDF without a model: its text and
// the pictures embedded in it (where a payment QR code usually is).
type pdfDoc struct {
	Pages  int
	Text   string
	Images []image.Image
}

// readPDF reads text and pictures. The PDF library panics on input it does
// not understand, so every step is guarded and a failed step only leaves
// its part empty.
func readPDF(data []byte) pdfDoc {
	var doc pdfDoc
	doc.Images = rawImages(data)
	r, err := safePDFReader(data)
	if err != nil {
		return doc
	}
	pages := pageList(r)
	doc.Pages = len(pages)
	var text strings.Builder
	for _, p := range pages {
		if text.Len() >= maxPDFText {
			break
		}
		if t, err := pageText(p, maxPDFText-text.Len()); err == nil {
			text.WriteString(t)
			text.WriteString("\n")
		}
	}
	doc.Text = text.String()
	return doc
}

func safePDFReader(data []byte) (r *pdf.Reader, err error) {
	defer func() {
		if x := recover(); x != nil {
			r, err = nil, fmt.Errorf("pdf: %v", x)
		}
	}()
	return pdf.NewReader(bytes.NewReader(data), int64(len(data)))
}

// maxPageNodes bounds the walk of the page tree: the library's own page
// lookup loops forever on a tree whose /Kids contain an ancestor.
const maxPageNodes = 500

// pageList walks the page tree depth first, in page order, up to
// maxPDFPages leaves and maxPageNodes nodes — a cycle only uses the budget up.
func pageList(r *pdf.Reader) (out []pdf.Page) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	budget := maxPageNodes
	var walk func(v pdf.Value, depth int)
	walk = func(v pdf.Value, depth int) {
		if budget <= 0 || len(out) >= maxPDFPages || depth > 32 {
			return
		}
		budget--
		switch v.Key("Type").Name() {
		case "Page":
			out = append(out, pdf.Page{V: v})
		case "Pages":
			kids := v.Key("Kids")
			for i := 0; i < kids.Len() && budget > 0; i++ {
				walk(kids.Index(i), depth+1)
			}
		}
	}
	walk(r.Trailer().Key("Root").Key("Pages"), 0)
	return out
}

// rawImages finds the pictures in a PDF by reading its image objects
// directly: the PDF library neither hands a JPEG over undecoded nor undoes PNG
// predictors, and those two cover how generators embed a QR code. Streams
// never sit inside object streams, so each image is a top-level object whose
// dictionary precedes its "stream" keyword.
func rawImages(data []byte) []image.Image {
	var out []image.Image
	pos, pixels := 0, 0
	for len(out) < maxPDFImages && pixels < maxPDFPixels {
		i := bytes.Index(data[pos:], []byte("stream"))
		if i < 0 {
			break
		}
		kw := pos + i
		pos = kw + len("stream")
		if kw >= 3 && string(data[kw-3:kw]) == "end" {
			continue
		}
		start := pos
		if start < len(data) && data[start] == '\r' {
			start++
		}
		if start < len(data) && data[start] == '\n' {
			start++
		}
		dictAt := bytes.LastIndex(data[max(0, kw-4096):kw], []byte("obj"))
		if dictAt < 0 {
			continue
		}
		dict := string(data[max(0, kw-4096)+dictAt : kw])
		if !imageDictRe.MatchString(dict) {
			continue
		}
		end := bytes.Index(data[start:], []byte("endstream"))
		if end < 0 {
			break
		}
		body := data[start : start+end]
		pos = start + end
		if img, ok := decodeImageObject(dict, body); ok {
			b := img.Bounds()
			pixels += b.Dx() * b.Dy()
			if pixels <= maxPDFPixels {
				out = append(out, img)
			}
		}
	}
	return out
}

var (
	imageDictRe = regexp.MustCompile(`/Subtype\s*/Image\b`)
	pdfIntRe    = func(key string) *regexp.Regexp { return regexp.MustCompile(`/` + key + `\s+(\d+)(?:\s|/|>|$)`) }
	widthRe     = pdfIntRe("Width")
	heightRe    = pdfIntRe("Height")
	bpcRe       = pdfIntRe("BitsPerComponent")
	predictorRe = pdfIntRe("Predictor")
	colorsRe    = pdfIntRe("Colors")
	columnsRe   = pdfIntRe("Columns")
	csRe        = regexp.MustCompile(`/ColorSpace\s*/(\w+)`)
	flateOnlyRe = regexp.MustCompile(`/Filter\s*(?:/FlateDecode|\[\s*/FlateDecode\s*\])`)
	maskRe      = regexp.MustCompile(`/ImageMask\s+true`)
	decodeInvRe = regexp.MustCompile(`/Decode\s*\[\s*1(?:\.0*)?\s+0(?:\.0*)?\s*\]`)
)

// sizeOK bounds each side before multiplying, so a forged size cannot wrap.
func sizeOK(w, h int) bool {
	return w > 0 && h > 0 && w <= maxImageSide && h <= maxImageSide && w*h <= maxImagePixels
}

func dictInt(re *regexp.Regexp, dict string) int {
	m := re.FindStringSubmatch(dict)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n > 1<<30 {
		return 0
	}
	return n
}

// decodeImageObject reads a DCT (JPEG) picture, or a Flate one of gray or
// RGB samples, or a stencil mask, at 1 or 8 bits, with or without a PNG
// predictor. Palettes, CMYK and other filters are left to the model.
func decodeImageObject(dict string, body []byte) (img image.Image, ok bool) {
	defer func() {
		if recover() != nil {
			img, ok = nil, false
		}
	}()
	switch {
	case strings.Contains(dict, "/DCTDecode"):
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
		if err != nil || !sizeOK(cfg.Width, cfg.Height) {
			return nil, false
		}
		img, err := jpeg.Decode(bytes.NewReader(body))
		return img, err == nil
	case !flateOnlyRe.MatchString(dict):
		return nil, false
	}
	w, h := dictInt(widthRe, dict), dictInt(heightRe, dict)
	if !sizeOK(w, h) {
		return nil, false
	}
	mask := maskRe.MatchString(dict)
	bpc := dictInt(bpcRe, dict)
	if mask {
		bpc = 1
	}
	if bpc != 1 && bpc != 8 {
		return nil, false
	}
	comps := 0
	if cs := csRe.FindStringSubmatch(dict); cs != nil {
		switch cs[1] {
		case "DeviceGray", "CalGray":
			comps = 1
		case "DeviceRGB", "CalRGB":
			comps = 3
		default:
			return nil, false
		}
	}
	if mask {
		comps = 1
	}
	if comps == 3 && bpc != 8 {
		return nil, false
	}
	if c := dictInt(columnsRe, dict); c != 0 && c != w {
		return nil, false
	}
	zr, err := zlib.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(zr, maxImageStream))
	if err != nil && len(raw) == 0 {
		return nil, false
	}
	pred := dictInt(predictorRe, dict)
	if comps == 0 {
		// An ICC-based colour space names its components elsewhere: tell
		// gray from RGB by how much data there is.
		comps = guessComps(len(raw), w, h, bpc, pred >= 10)
		if comps == 0 || comps == 3 && bpc != 8 {
			return nil, false
		}
	}
	if c := dictInt(colorsRe, dict); c != 0 && c != comps {
		return nil, false
	}
	stride := (w*comps*bpc + 7) / 8
	if pred >= 10 {
		raw, ok = unpredictPNG(raw, stride, max(1, comps*bpc/8), h)
		if !ok {
			return nil, false
		}
	} else if pred > 1 {
		return nil, false
	}
	if len(raw) < stride*h {
		return nil, false
	}
	invert := decodeInvRe.MatchString(dict)
	return samplesToImage(raw, w, h, comps, bpc, stride, invert), true
}

func guessComps(n, w, h, bpc int, predicted bool) int {
	for _, c := range []int{1, 3} {
		stride := (w*c*bpc + 7) / 8
		if predicted {
			stride++
		}
		if n == stride*h {
			return c
		}
	}
	return 0
}

// unpredictPNG undoes PNG row filters (predictors 10–15: every row starts
// with its filter type byte).
func unpredictPNG(raw []byte, stride, bpp, h int) ([]byte, bool) {
	if len(raw) < (stride+1)*h {
		return nil, false
	}
	out := make([]byte, stride*h)
	prev := make([]byte, stride)
	for y := 0; y < h; y++ {
		ft := raw[y*(stride+1)]
		src := raw[y*(stride+1)+1 : (y+1)*(stride+1)]
		cur := out[y*stride : (y+1)*stride]
		for x := 0; x < stride; x++ {
			var a, c byte
			if x >= bpp {
				a, c = cur[x-bpp], prev[x-bpp]
			}
			b := prev[x]
			switch ft {
			case 0:
				cur[x] = src[x]
			case 1:
				cur[x] = src[x] + a
			case 2:
				cur[x] = src[x] + b
			case 3:
				cur[x] = src[x] + byte((int(a)+int(b))/2)
			case 4:
				cur[x] = src[x] + paeth(a, b, c)
			default:
				return nil, false
			}
		}
		prev = cur
	}
	return out, true
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// samplesToImage builds the picture. A stencil mask paints where the sample
// is 0 and a 1-bit gray picture is black at 0, so both read the same; a
// /Decode [1 0] flips them.
func samplesToImage(raw []byte, w, h, comps, bpc, stride int, invert bool) image.Image {
	if comps == 3 {
		out := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := raw[y*stride:]
			for x := 0; x < w; x++ {
				o := out.PixOffset(x, y)
				copy(out.Pix[o:o+3], row[x*3:x*3+3])
				out.Pix[o+3] = 0xff
			}
		}
		return out
	}
	out := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := raw[y*stride:]
		for x := 0; x < w; x++ {
			var g byte
			if bpc == 8 {
				g = row[x]
			} else if row[x/8]&(0x80>>(x%8)) != 0 {
				g = 0xff
			}
			if invert {
				g = 0xff - g
			}
			out.Pix[y*out.Stride+x] = g
		}
	}
	return out
}
