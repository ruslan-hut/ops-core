package influence

import "strings"

// Kinds of an integration, the pult's KINDS. KindAd, KindAdContent and
// KindUnboxing are adverts on the blogger's own page; the rest is work that
// brings the brand something else and is measured nowhere.
const (
	KindAd        = "ad"
	KindAdContent = "ad_content"
	KindContent   = "content"
	KindUnboxing  = "unboxing"
	KindPressPack = "presspack"
	KindLive      = "live"
	KindStories   = "stories"
)

// Kinds is every kind in the pult's order.
var Kinds = []string{KindAd, KindAdContent, KindContent, KindUnboxing, KindPressPack, KindLive, KindStories}

// kindWords reads «Вид» of the transfer: the export writes the codes, a
// hand-kept sheet the pult's labels (KINDS) or its short words (KIND_MAP).
var kindWords = map[string]string{
	KindAd: KindAd, "реклама": KindAd, "реклама на сторінці блогера": KindAd, "безкоштовно": KindAd,
	KindAdContent: KindAdContent, "реклама + контент": KindAdContent,
	KindContent: KindContent, "контент": KindContent, "контент для сторінки dark": KindContent,
	KindUnboxing: KindUnboxing, "розпаковка": KindUnboxing, "анпакінг (безкоштовний)": KindUnboxing,
	KindPressPack: KindPressPack, "преспак": KindPressPack, "преспак (розсилка)": KindPressPack,
	KindLive: KindLive, "прямий ефір": KindLive,
	KindStories: KindStories, "тільки сторіс": KindStories,
}

// KnownKind reports whether s is one of Kinds ("" means an advert).
func KnownKind(s string) bool {
	return s == "" || containsField(Kinds, s)
}

// IsAd is the one answer to "is this an advert" (the pult's isAdKind). An
// empty kind is one: everything stored before the field was filled in is.
func (a Ad) IsAd() bool { return isAdvertKind(a.Kind) }

func isAdvertKind(kind string) bool {
	switch kind {
	case "", KindAd, KindAdContent, KindUnboxing:
		return true
	}
	return false
}

// Counted reports whether the integration counts in the plan, the fact and
// every figure made of them: an advert that was not cancelled.
func (a Ad) Counted() bool { return a.Live() && a.IsAd() }

// Adverts keeps the adverts of a list, cancelled ones included.
func Adverts(ads []Ad) []Ad {
	out := make([]Ad, 0, len(ads))
	for _, a := range ads {
		if a.IsAd() {
			out = append(out, a)
		}
	}
	return out
}

// sameKind treats an unset kind and «ad» as one, so a file that spells the
// default out changes nothing.
func sameKind(a, b string) bool {
	return a == b || (a == "" && b == KindAd) || (a == KindAd && b == "")
}

// parseKind reads a «Вид» cell; an empty one is not known.
func parseKind(cell string) (code string, ok bool) {
	s := strings.ToLower(strings.TrimSpace(cell))
	if s == "" {
		return "", true
	}
	code, ok = kindWords[s]
	return code, ok
}

// kindKey tells a non-advert's AdKey apart from an advert's: a live and a
// reel agreed for one day are two integrations, and the row of one must not
// adopt the other.
func kindKey(key, kind string) string {
	if isAdvertKind(kind) {
		return key
	}
	return key + "|" + kind
}
