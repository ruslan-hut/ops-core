package paymentreq

import "strings"

// Check is what a code-side check says about one field: the form shows it
// next to the value and never changes the value itself.
type Check string

const (
	// CheckPassed means the value's own checksum holds.
	CheckPassed Check = "passed"
	// CheckFailed means the value cannot be right as written.
	CheckFailed Check = "failed"
	// CheckSkipped means there was nothing this check can judge: an empty
	// value, or a code of a kind without a checksum.
	CheckSkipped Check = "skipped"
)

// ibanLenUA is the length of a Ukrainian IBAN.
const ibanLenUA = 29

// CheckIBAN verifies an IBAN by ISO 13616 (MOD 97-10, ISO 7064), the same
// rule 1C's ШаблоныКодов.РассчитатьКонтрольнуюСуммуIBAN applies. Spaces are
// ignored, as people write it in groups of four. A Ukrainian IBAN must also
// be 29 characters long; other countries' lengths are not checked.
func CheckIBAN(s string) Check {
	s = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	if s == "" {
		return CheckSkipped
	}
	if len(s) < 15 || len(s) > 34 {
		return CheckFailed
	}
	for i, r := range s {
		switch {
		case i < 2 && (r < 'A' || r > 'Z'):
			return CheckFailed
		case i >= 2 && i < 4 && (r < '0' || r > '9'):
			return CheckFailed
		case (r < '0' || r > '9') && (r < 'A' || r > 'Z'):
			return CheckFailed
		}
	}
	if s[:2] == "UA" && len(s) != ibanLenUA {
		return CheckFailed
	}
	// 00, 01 and 99 are never issued: a computed check is always 02..98.
	if d := s[2:4]; d == "00" || d == "01" || d == "99" {
		return CheckFailed
	}
	rem := 0
	for _, r := range s[4:] + s[:4] {
		if r >= 'A' {
			rem = (rem*100 + int(r-'A') + 10) % 97
		} else {
			rem = (rem*10 + int(r-'0')) % 97
		}
	}
	if rem != 1 {
		return CheckFailed
	}
	return CheckPassed
}

// CheckTaxCode verifies a Ukrainian registration code by its length, the way
// 1C keeps them in one field: 8 digits are an ЄДРПОУ, 10 digits an РНОКПП.
// Anything else — empty, a passport number of a person who refused an РНОКПП,
// a foreign code — has no checksum here and is skipped. Spaces are ignored.
func CheckTaxCode(s string) Check {
	s = strings.Join(strings.Fields(s), "")
	if s == "" || !allDigits(s) {
		return CheckSkipped
	}
	switch len(s) {
	case 8:
		return verdict(edrpouValid(digits(s)))
	case 10:
		return verdict(rnokppValid(digits(s)))
	}
	return CheckSkipped
}

// edrpouValid applies the ЄДРПОУ check digit rule: weights 1..7, or 7,1..6 for
// codes between 30000000 and 60000000; a remainder of 10 is retried with each
// weight raised by 2, and a second 10 counts as 0.
func edrpouValid(d []int) bool {
	n := 0
	for _, v := range d {
		n = n*10 + v
	}
	w := []int{1, 2, 3, 4, 5, 6, 7}
	if n >= 30000000 && n <= 60000000 {
		w = []int{7, 1, 2, 3, 4, 5, 6}
	}
	ctrl := weighted(d, w, 0) % 11
	if ctrl >= 10 {
		ctrl = weighted(d, w, 2) % 11
		if ctrl == 10 {
			ctrl = 0
		}
	}
	return ctrl == d[7]
}

// rnokppValid applies the РНОКПП check digit rule: weights -1,5,7,9,4,6,10,5,7
// over the first nine digits, the sum modulo 11, then modulo 10.
func rnokppValid(d []int) bool {
	sum := weighted(d, []int{-1, 5, 7, 9, 4, 6, 10, 5, 7}, 0)
	ctrl := ((sum % 11) + 11) % 11 % 10
	return ctrl == d[9]
}

func weighted(d, w []int, add int) int {
	sum := 0
	for i, k := range w {
		sum += d[i] * (k + add)
	}
	return sum
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func digits(s string) []int {
	out := make([]int, len(s))
	for i := range s {
		out[i] = int(s[i] - '0')
	}
	return out
}

func verdict(ok bool) Check {
	if ok {
		return CheckPassed
	}
	return CheckFailed
}
