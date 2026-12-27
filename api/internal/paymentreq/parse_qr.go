package paymentreq

import (
	"encoding/base64"
	"image"
	"image/color"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	"github.com/makiuchi-d/gozxing/qrcode"
	"golang.org/x/text/encoding/charmap"
)

// nbuQR is what the NBU payment QR code carries.
type nbuQR struct {
	Name, IBAN, Currency, Amount, Code, Purpose string
}

var (
	ibanLineRe   = regexp.MustCompile(`^[A-Z]{2}\d{2}[A-Z0-9]{11,30}$`)
	qrAmountRe   = regexp.MustCompile(`^([A-Z]{3})(\d{1,10}(?:\.\d{1,2})?)$`)
	base64TextRe = regexp.MustCompile(`^[A-Za-z0-9_\-+/=]+$`)
)

// parseNBUPayload reads the text of a payment QR code (NBU rules on payment
// QR codes, formats 001–003): lines after the service mark "BCD", version,
// encoding (1 — UTF-8, 2 — Windows-1251) and function, either as they are or
// Base64URL-encoded at the end of a bank.gov.ua link. The fields are found by
// their place next to the IBAN line rather than by a fixed line number, so a
// version that adds a field ahead of the recipient still reads: name, IBAN,
// currency+amount, recipient code, then the purpose two reserved lines later.
func parseNBUPayload(text string) (nbuQR, bool) {
	raw := qrBytes(text)
	if i := strings.LastIndex(string(raw), "/"); i >= 0 && strings.Contains(string(raw), "://") {
		seg := string(raw[i+1:])
		if j := strings.IndexAny(seg, "?#"); j >= 0 {
			seg = seg[:j]
		}
		dec, ok := decodeBase64URL(seg)
		if !ok {
			return nbuQR{}, false
		}
		raw = dec
	}
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) < 8 || strings.TrimSpace(lines[0]) != "BCD" {
		return nbuQR{}, false
	}
	if strings.TrimSpace(lines[2]) == "2" {
		if dec, err := charmap.Windows1251.NewDecoder().Bytes(raw); err == nil {
			lines = strings.Split(strings.ReplaceAll(string(dec), "\r\n", "\n"), "\n")
		}
	} else if !utf8.Valid(raw) {
		return nbuQR{}, false
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	at := -1
	for i := 4; i < len(lines); i++ {
		if ibanLineRe.MatchString(normalIBAN(lines[i])) {
			at = i
			break
		}
	}
	if at < 0 {
		return nbuQR{}, false
	}
	out := nbuQR{Name: lines[at-1], IBAN: normalIBAN(lines[at])}
	line := func(i int) string {
		if i < len(lines) {
			return lines[i]
		}
		return ""
	}
	if m := qrAmountRe.FindStringSubmatch(normalAmount(line(at + 1))); m != nil {
		out.Currency = m[1]
		out.Amount = normalAmount(m[2])
	}
	out.Code = strings.Join(strings.Fields(line(at+2)), "")
	out.Purpose = line(at + 5)
	if out.Purpose == "" {
		for i := at + 3; i < len(lines); i++ {
			if len(lines[i]) > len(out.Purpose) {
				out.Purpose = lines[i]
			}
		}
	}
	return out, true
}

// qrBytes recovers the code's bytes. The reader is told to read byte mode as
// ISO-8859-1, which maps every byte to the rune of the same value, so the
// encoding the code declares on its third line can be applied afterwards. A
// code with its own ECI marker comes back decoded already and is kept.
func qrBytes(text string) []byte {
	b := make([]byte, 0, len(text))
	for _, r := range text {
		if r > 0xff {
			return []byte(text)
		}
		b = append(b, byte(r))
	}
	return b
}

func decodeBase64URL(s string) ([]byte, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	if s == "" || !base64TextRe.MatchString(s) {
		return nil, false
	}
	s = strings.NewReplacer("+", "-", "/", "_").Replace(s)
	b, err := base64.RawURLEncoding.DecodeString(s)
	return b, err == nil
}

// findNBUQR looks for a payment QR code in a picture. Several codes may sit on
// one document (a signing service's own code beside the payment one), so all
// of them are read and the first that is a payment code wins.
func findNBUQR(img image.Image) (nbuQR, bool) {
	for _, candidate := range qrCandidates(img) {
		for _, text := range decodeQRs(candidate) {
			if q, ok := parseNBUPayload(text); ok {
				return q, true
			}
		}
	}
	return nbuQR{}, false
}

// qrCandidates are the versions of a picture worth reading: as it is, a
// smaller copy of a large photo (the detector does better at moderate size),
// and a small embedded code blown up with a quiet zone around it.
func qrCandidates(img image.Image) []image.Image {
	b := img.Bounds()
	long := max(b.Dx(), b.Dy())
	short := min(b.Dx(), b.Dy())
	out := []image.Image{img}
	switch {
	case long > 1600:
		out = append(out, downscale(img, 1600))
	case short > 0 && short < 300:
		// Only a code-shaped picture is blown up, and only so far.
		if k := (300 + short - 1) / short; long*min(k, 8) <= 2400 {
			out = append(out, padAndScale(img, k))
		}
	}
	return out
}

var qrHints = map[gozxing.DecodeHintType]interface{}{
	gozxing.DecodeHintType_TRY_HARDER:    true,
	gozxing.DecodeHintType_CHARACTER_SET: "ISO-8859-1",
}

func decodeQRs(img image.Image) (texts []string) {
	defer func() {
		if recover() != nil {
			texts = nil
		}
	}()
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return nil
	}
	if res, err := multiqr.NewQRCodeMultiReader().DecodeMultiple(bmp, qrHints); err == nil {
		for _, r := range res {
			texts = append(texts, r.GetText())
		}
	}
	if len(texts) == 0 {
		if r, err := qrcode.NewQRCodeReader().Decode(bmp, qrHints); err == nil {
			texts = append(texts, r.GetText())
		}
	}
	return texts
}

// padAndScale enlarges a small picture by an integer factor (nearest pixel,
// so module edges stay sharp) on a white margin: a code cut out of a PDF
// often has no quiet zone of its own.
func padAndScale(img image.Image, k int) image.Image {
	k = min(max(k, 1), 8)
	b := img.Bounds()
	pad := 16 * k
	out := image.NewGray(image.Rect(0, 0, b.Dx()*k+2*pad, b.Dy()*k+2*pad))
	for i := range out.Pix {
		out.Pix[i] = 0xff
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			g := color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray)
			for dy := 0; dy < k; dy++ {
				row := (pad+y*k+dy)*out.Stride + pad + x*k
				for dx := 0; dx < k; dx++ {
					out.Pix[row+dx] = g.Y
				}
			}
		}
	}
	return out
}
