// Package signedcms takes the signed file out of an electronic-signature
// container: a CMS SignedData (PKCS #7, CAdES — the .p7s Ukrainian signing
// services produce) with the document attached. It only unpacks; whether the
// signature is valid is not its question.
package signedcms

import (
	"bytes"
	"encoding/base64"
	"errors"
)

// ErrNotContainer means the bytes are not a signed-data container with the
// document inside (a detached signature has none).
var ErrNotContainer = errors.New("not a signed-data container with attached content")

// maxDepth bounds containers inside containers: a document signed by several
// parties in turn is wrapped once per signature.
const maxDepth = 4

// oidSignedData is 1.2.840.113549.1.7.2, DER-encoded.
var oidSignedData = []byte{0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x07, 0x02}

// Unwrap returns the document inside a container, unwrapping nested ones.
// A container saved as Base64 (with or without PEM armour) is read too.
func Unwrap(data []byte) ([]byte, error) {
	out, err := unwrapOnce(data)
	if err != nil {
		return nil, err
	}
	for i := 1; i < maxDepth; i++ {
		inner, err := unwrapOnce(out)
		if err != nil {
			break
		}
		out = inner
	}
	return out, nil
}

// IsContainer reports whether Unwrap would find a document in data.
func IsContainer(data []byte) bool {
	_, err := unwrapOnce(data)
	return err == nil
}

func unwrapOnce(data []byte) ([]byte, error) {
	if len(data) > 0 && data[0] != 0x30 {
		if der, ok := fromBase64(data); ok {
			data = der
		}
	}
	return content(data)
}

// fromBase64 reads a Base64 container, dropping PEM armour lines. A file
// whose opening is not Base64 or PEM is refused before anything is copied.
func fromBase64(data []byte) ([]byte, bool) {
	if !looksBase64(data[:min(len(data), 64)]) {
		return nil, false
	}
	var b bytes.Buffer
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if bytes.HasPrefix(line, []byte("-----")) {
			continue
		}
		b.Write(line)
	}
	der, err := base64.StdEncoding.DecodeString(b.String())
	if err != nil || len(der) == 0 || der[0] != 0x30 {
		return nil, false
	}
	return der, true
}

func looksBase64(head []byte) bool {
	head = bytes.TrimSpace(head)
	if bytes.HasPrefix(head, []byte("-----BEGIN")) {
		return true
	}
	if len(head) < 16 {
		return false
	}
	for _, c := range head {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/', c == '=', c == '\r', c == '\n':
		default:
			return false
		}
	}
	return true
}

// content walks ContentInfo → SignedData → EncapsulatedContentInfo → eContent.
func content(data []byte) ([]byte, error) {
	ci, _, err := next(data)
	if err != nil || ci.tag != tagSequence {
		return nil, ErrNotContainer
	}
	parts, err := children(ci)
	if err != nil || len(parts) < 2 || parts[0].tag != tagOID || !bytes.Equal(parts[0].body, oidSignedData) || parts[1].tag != tagCtx0 {
		return nil, ErrNotContainer
	}
	sdWrap, err := children(parts[1])
	if err != nil || len(sdWrap) != 1 || sdWrap[0].tag != tagSequence {
		return nil, ErrNotContainer
	}
	sd, err := children(sdWrap[0])
	// version, digestAlgorithms, encapContentInfo, ...
	if err != nil || len(sd) < 3 || sd[2].tag != tagSequence {
		return nil, ErrNotContainer
	}
	eci, err := children(sd[2])
	if err != nil || len(eci) < 2 || eci[1].tag != tagCtx0 {
		return nil, ErrNotContainer
	}
	octets, err := children(eci[1])
	if err != nil || len(octets) != 1 {
		return nil, ErrNotContainer
	}
	body, err := octetString(octets[0], 0, new(int))
	if err != nil || len(body) == 0 {
		return nil, ErrNotContainer
	}
	return body, nil
}

// Tags as they appear on the wire (class, constructed bit and number).
const (
	tagOctetString       = 0x04
	tagOctetsConstructed = 0x24
	tagOID               = 0x06
	tagSequence          = 0x30
	tagCtx0              = 0xa0
)

// tlv is one BER element. For an indefinite length, body runs up to (not
// including) the end-of-contents octets.
type tlv struct {
	tag  byte
	body []byte
}

// next reads one BER element off the front of b. BER, not DER: signing tools
// often write the content as an indefinite-length, chunked OCTET STRING.
func next(b []byte) (tlv, []byte, error) { return nextAt(b, 0) }

// maxNesting bounds indefinite-length elements inside each other, so a
// crafted file cannot drive the walk arbitrarily deep.
const maxNesting = 32

func nextAt(b []byte, depth int) (tlv, []byte, error) {
	if len(b) < 2 || depth > maxNesting {
		return tlv{}, nil, ErrNotContainer
	}
	tag := b[0]
	if tag&0x1f == 0x1f {
		return tlv{}, nil, ErrNotContainer // high tag numbers never occur here
	}
	l := int(b[1])
	rest := b[2:]
	switch {
	case l < 0x80:
	case l == 0x80:
		if tag&0x20 == 0 {
			return tlv{}, nil, ErrNotContainer
		}
		end, err := indefiniteEnd(rest, depth+1)
		if err != nil {
			return tlv{}, nil, err
		}
		return tlv{tag: tag, body: rest[:end]}, rest[end+2:], nil
	default:
		n := l & 0x7f
		if n > 4 || len(rest) < n {
			return tlv{}, nil, ErrNotContainer
		}
		l = 0
		for _, c := range rest[:n] {
			l = l<<8 | int(c)
		}
		rest = rest[n:]
	}
	if l < 0 || l > len(rest) {
		return tlv{}, nil, ErrNotContainer
	}
	return tlv{tag: tag, body: rest[:l]}, rest[l:], nil
}

// indefiniteEnd finds the end-of-contents octets closing an element whose
// body starts at b.
func indefiniteEnd(b []byte, depth int) (int, error) {
	pos := 0
	for {
		if len(b)-pos >= 2 && b[pos] == 0 && b[pos+1] == 0 {
			return pos, nil
		}
		_, rest, err := nextAt(b[pos:], depth)
		if err != nil {
			return 0, err
		}
		pos = len(b) - len(rest)
	}
}

func children(t tlv) ([]tlv, error) {
	var out []tlv
	b := t.body
	for len(b) > 0 {
		c, rest, err := next(b)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
		b = rest
	}
	return out, nil
}

// maxChunkNesting bounds chunked OCTET STRINGs inside each other (BER allows
// it, signing tools nest one level at most); maxContent bounds the document.
const (
	maxChunkNesting = 8
	maxContent      = 64 << 20
)

// octetString joins a primitive or chunked (constructed) OCTET STRING.
func octetString(t tlv, depth int, total *int) ([]byte, error) {
	switch t.tag {
	case tagOctetString:
		*total += len(t.body)
		if *total > maxContent {
			return nil, ErrNotContainer
		}
		return t.body, nil
	case tagOctetsConstructed:
		if depth >= maxChunkNesting {
			return nil, ErrNotContainer
		}
		parts, err := children(t)
		if err != nil {
			return nil, err
		}
		var out []byte
		for _, p := range parts {
			b, err := octetString(p, depth+1, total)
			if err != nil {
				return nil, err
			}
			out = append(out, b...)
		}
		return out, nil
	}
	return nil, ErrNotContainer
}
