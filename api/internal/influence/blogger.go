package influence

import (
	"regexp"
	"strings"
	"time"
)

// The blogger card follows the MVP's field registry («influence pult spec —
// реєстр полів», rows BL-034…BL-058 and the DB rows under `bloggers`), with
// two deliberate changes:
//
//   - A card has an id of its own (BL…), not the Instagram handle. In the
//     MVP the handle was the document id, which made renaming a card a
//     delete-and-recreate and merging a manual repair (BL-035). Ads, shipments
//     and the promo code point at the id, so a handle change is one field.
//   - The promo code lives on the blogger, not on the ad as in the MVP
//     (integrations.promo): one permanent code per blogger, and OpsCore keeps
//     the link between code and blogger (decision C9).
//
// The Claude-written fields of the registry (claudeViews, claudeProposal,
// claudeRequest, needsCheck) are not here: they arrive with the Instagram
// agent, and storing them before there is anything to write them would only
// fix a shape nobody has tested.

// Blogger statuses, as the MVP spells them.
const (
	BloggerStatusNone   = ""
	BloggerStatusActive = "active"
	BloggerStatusTalks  = "talks"
	BloggerStatusStop   = "stop"
)

// Blogger types (btype).
const (
	BloggerTypeBlogger = "blogger"
	BloggerTypeTeacher = "teacher"
	BloggerTypeMaster  = "master"
	BloggerTypeStudio  = "studio"
)

// Experience of working with a blogger (quality).
const (
	QualityTop  = "top"
	QualityAvg  = "avg"
	QualityBad  = "bad"
	QualityNone = "none"
)

// Currencies a blogger's price may be in (CURRENCIES in the MVP).
var Currencies = []string{"EUR", "UAH", "USD", "PLN", "GBP", "CZK", "RON", "HUF", "KZT", "MDL", "GEL"}

// handleRe is the Instagram handle as the MVP accepts it: lower-case letters,
// digits, dot and underscore, at most 30 characters (BL-034).
var handleRe = regexp.MustCompile(`^[a-z0-9._]{1,30}$`)

// promoRe keeps a promo code to what a shop can actually print: upper-case
// latin letters, digits, dash and underscore.
var promoRe = regexp.MustCompile(`^[A-Z0-9_-]{2,32}$`)

// Shipping is where a parcel goes. Every field of it is personal data and is
// stored sealed (see personal.go); it never travels with a list, only with
// the one card and only to whoever may open the section.
type Shipping struct {
	Country string `bson:"country,omitempty" json:"country,omitempty"`
	Name    string `bson:"name,omitempty"    json:"name,omitempty"`
	Surname string `bson:"surname,omitempty" json:"surname,omitempty"`
	Code    string `bson:"code,omitempty"    json:"code,omitempty"`
	Phone   string `bson:"phone,omitempty"   json:"phone,omitempty"`
	City    string `bson:"city,omitempty"    json:"city,omitempty"`
	Zip     string `bson:"zip,omitempty"     json:"zip,omitempty"`
	Addr    string `bson:"addr,omitempty"    json:"addr,omitempty"`
	Email   string `bson:"email,omitempty"   json:"email,omitempty"`
	Note    string `bson:"note,omitempty"    json:"note,omitempty"`
	// Raw is the blogger's own message, kept as it came: the parsed cells
	// above are a reading of it, and a courier dispute is settled by the
	// original (BL-051, shipRaw).
	Raw string `bson:"raw,omitempty" json:"raw,omitempty"`
}

// Empty reports whether nothing was filled in.
func (s Shipping) Empty() bool {
	return s == Shipping{}
}

// Blogger is one Instagram account the company works with.
type Blogger struct {
	ID     string `bson:"_id"              json:"id"`
	Handle string `bson:"handle"           json:"handle"`
	Name   string `bson:"name,omitempty"   json:"name,omitempty"`
	Status string `bson:"status,omitempty" json:"status,omitempty"`
	Type   string `bson:"btype,omitempty"  json:"type,omitempty"`

	Country string `bson:"country,omitempty" json:"country,omitempty"`
	City    string `bson:"city,omitempty"    json:"city,omitempty"`
	Niche   string `bson:"niche,omitempty"   json:"niche,omitempty"`
	Contact string `bson:"contact,omitempty" json:"contact,omitempty"`

	Followers     int64      `bson:"followers,omitempty"      json:"followers,omitempty"`
	FollowersAt   *time.Time `bson:"followers_at,omitempty"   json:"followersAt,omitempty"`
	FollowersSrc  string     `bson:"followers_src,omitempty"  json:"followersSrc,omitempty"`
	FollowersPrev int64      `bson:"followers_prev,omitempty" json:"followersPrev,omitempty"`
	AvgViews      float64    `bson:"avg_views,omitempty"      json:"avgViews,omitempty"`
	// ClaudeViews is Claude's reading of the recent reels, beside the
	// manager's AvgViews and never mixed into it.
	ClaudeViews *ClaudeViews `bson:"claude_views,omitempty" json:"claudeViews,omitempty"`
	TikTokViews float64      `bson:"tiktok_views,omitempty"   json:"tiktokViews,omitempty"`
	ER          float64      `bson:"er,omitempty"             json:"er,omitempty"`

	Currency      string  `bson:"currency,omitempty"       json:"currency,omitempty"`
	PriceReels    float64 `bson:"price_reels,omitempty"    json:"priceReels,omitempty"`
	PriceCollab   float64 `bson:"price_collab,omitempty"   json:"priceCollab,omitempty"`
	PricePost     float64 `bson:"price_post,omitempty"     json:"pricePost,omitempty"`
	PriceStories  float64 `bson:"price_stories,omitempty"  json:"priceStories,omitempty"`
	PriceNote     string  `bson:"price_note,omitempty"     json:"priceNote,omitempty"`
	Quality       string  `bson:"quality,omitempty"        json:"quality,omitempty"`
	Rating        int     `bson:"rating,omitempty"         json:"rating,omitempty"`
	ContentManual float64 `bson:"content_manual,omitempty" json:"contentManual,omitempty"`
	LongTerm      bool    `bson:"long_term,omitempty"      json:"longTerm,omitempty"`
	Notes         string  `bson:"notes,omitempty"          json:"notes,omitempty"`

	// PromoCode is the blogger's one permanent code (C9). Stored upper-case
	// and unique across live cards; sales come back from 1C against it.
	PromoCode string `bson:"promo_code,omitempty" json:"promoCode,omitempty"`

	// ShipEnc holds the sealed Shipping; the plain value never reaches the
	// database and never leaves in a list.
	ShipEnc string     `bson:"ship_enc,omitempty" json:"-"`
	ShipAt  *time.Time `bson:"ship_at,omitempty"  json:"shipAt,omitempty"`
	// HasShipping tells a reader that details exist without revealing them.
	HasShipping bool `bson:"-" json:"hasShipping,omitempty"`

	// CounterpartyKey is the 1C контрагент created the first time something
	// was shipped to this blogger (C5); 1C returns it when it accepts.
	CounterpartyKey string `bson:"counterparty_key,omitempty" json:"counterpartyKey,omitempty"`

	Source     []string `bson:"source,omitempty"      json:"source,omitempty"`
	OldHandles []string `bson:"old_handles,omitempty" json:"oldHandles,omitempty"`
	// MergedFrom lists the cards folded into this one by a rename onto its
	// handle (merge.go); MergedInto is set on such a card, archived since,
	// so an old link finds the card it became.
	MergedFrom []string   `bson:"merged_from,omitempty" json:"mergedFrom,omitempty"`
	MergedInto string     `bson:"merged_into,omitempty" json:"mergedInto,omitempty"`
	Archived   bool       `bson:"archived,omitempty"    json:"archived,omitempty"`
	CreatedAt  time.Time  `bson:"created_at"            json:"createdAt"`
	CreatedBy  string     `bson:"created_by,omitempty"  json:"createdBy,omitempty"`
	UpdatedAt  *time.Time `bson:"updated_at,omitempty"  json:"updatedAt,omitempty"`
	UpdatedBy  string     `bson:"updated_by,omitempty"  json:"updatedBy,omitempty"`
}

// ClaudeViews is the average of a blogger's last reels as Claude counted it
// (the pult's claudeViews): Used reels of N, Cut outliers left out.
type ClaudeViews struct {
	Avg  float64    `bson:"avg"            json:"avg"`
	N    int        `bson:"n,omitempty"    json:"n,omitempty"`
	Used int        `bson:"used,omitempty" json:"used,omitempty"`
	Cut  int        `bson:"cut,omitempty"  json:"cut,omitempty"`
	From *time.Time `bson:"from,omitempty" json:"from,omitempty"`
	To   *time.Time `bson:"to,omitempty"   json:"to,omitempty"`
	At   *time.Time `bson:"at,omitempty"   json:"at,omitempty"`
	Note string     `bson:"note,omitempty" json:"note,omitempty"`
}

// same reports whether two readings say the same.
func (c *ClaudeViews) same(o *ClaudeViews) bool {
	if c == nil || o == nil {
		return c == o
	}
	return c.Avg == o.Avg && c.N == o.N && c.Used == o.Used && c.Cut == o.Cut && c.Note == o.Note &&
		sameDay(c.From, o.From) && sameDay(c.To, o.To) && sameDay(c.At, o.At)
}

// ClaudeAvg is Claude's average, or zero when there is no reading.
func (b Blogger) ClaudeAvg() float64 {
	if b.ClaudeViews == nil {
		return 0
	}
	return b.ClaudeViews.Avg
}

// NormHandle lower-cases a handle and drops the decoration people paste with
// it — a leading @, a full profile URL, surrounding spaces.
func NormHandle(in string) string {
	s := strings.TrimSpace(strings.ToLower(in))
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimPrefix(s, "www.")
	s = strings.TrimPrefix(s, "instagram.com/")
	s = strings.TrimPrefix(s, "@")
	if i := strings.IndexAny(s, "/?"); i >= 0 {
		s = s[:i]
	}
	return s
}

// ValidHandle reports whether s is a handle Instagram could carry.
func ValidHandle(s string) bool { return handleRe.MatchString(s) }

// NormPromo upper-cases and trims a promo code.
func NormPromo(in string) string { return strings.ToUpper(strings.TrimSpace(in)) }

// ValidPromo reports whether s is a printable promo code.
func ValidPromo(s string) bool { return promoRe.MatchString(s) }

// KnownStatusCode reports whether s is a blogger status.
func KnownStatusCode(s string) bool {
	switch s {
	case BloggerStatusNone, BloggerStatusActive, BloggerStatusTalks, BloggerStatusStop:
		return true
	}
	return false
}

// KnownType reports whether s is a blogger type ("" means not set).
func KnownType(s string) bool {
	switch s {
	case "", BloggerTypeBlogger, BloggerTypeTeacher, BloggerTypeMaster, BloggerTypeStudio:
		return true
	}
	return false
}

// KnownQuality reports whether s is an experience code ("" means not set).
func KnownQuality(s string) bool {
	switch s {
	case "", QualityTop, QualityAvg, QualityBad, QualityNone:
		return true
	}
	return false
}

// KnownCurrency reports whether s is one of the currencies a price may use.
func KnownCurrency(s string) bool {
	for _, c := range Currencies {
		if c == s {
			return true
		}
	}
	return false
}

// Criterion is one line of the card's «Відбір (Notion)»: a threshold from
// the company's selection rules and whether the blogger meets it. NA is a
// number nobody has entered yet.
type Criterion struct {
	Key string  `json:"key"`
	Min float64 `json:"min"`
	OK  bool    `json:"ok"`
	NA  bool    `json:"na,omitempty"`
}

// Selection thresholds (Notion, the pult's criteria): followers from 3 000 in
// Ukraine and 2 000 elsewhere, views from 5 000 for a barter.
const (
	MinFollowersUA    = 3000
	MinFollowers      = 2000
	MinViewsForBarter = 5000
)

// Criteria checks a blogger against the selection rules.
func Criteria(b Blogger) []Criterion {
	minF := float64(MinFollowers)
	if b.Country == "UA" {
		minF = MinFollowersUA
	}
	return []Criterion{
		{Key: "followers", Min: minF, OK: float64(b.Followers) >= minF, NA: b.Followers <= 0},
		{Key: "views", Min: MinViewsForBarter, OK: b.AvgViews >= MinViewsForBarter, NA: b.AvgViews <= 0},
	}
}

// AdPrice is a blogger's price as the card shows it: from their latest ad
// with a budget, or none.
type AdPrice struct {
	Currency string  `json:"currency"`
	Value    float64 `json:"value"`
	// At is the latest ad's date (out, else planned) or its month.
	At   string `json:"at"`
	AdID string `json:"adId"`
}

// LastAdPrice is «Ціна співпраці» once the blogger has ads: the fee plus
// the barter of their most recent live ad that has either. The input ads
// are in the reporting currency (adsInBase).
func LastAdPrice(ads []Ad) (AdPrice, bool) {
	var best AdPrice
	found := false
	for _, a := range ads {
		if !a.Counted() {
			continue
		}
		v := a.Fee + a.BarterValue
		if !(v > 0) {
			continue
		}
		at := adDay(a)
		if !found || at > best.At {
			best, found = AdPrice{Value: v, At: at, AdID: a.ID}, true
		}
	}
	return best, found
}

// adDay is the date an ad is ordered by: out, else planned, else its month.
func adDay(a Ad) string {
	switch {
	case a.PublishedAt != nil:
		return a.PublishedAt.Format(time.DateOnly)
	case a.PlannedDate != nil:
		return a.PlannedDate.Format(time.DateOnly)
	}
	return a.Month
}

// Fields a card must have before the blogger gets a new ad (REQ in the
// pult): country, followers, average views and a price.
const (
	ReqCountry   = "country"
	ReqFollowers = "followers"
	ReqAvgViews  = "avgViews"
	ReqPrice     = "price"
)

// MissingFields lists what the card lacks, in the pult's order. The price is
// there when an ad gives one or the card has its own.
func MissingFields(b Blogger, hasAdPrice bool) []string {
	out := []string{}
	if b.Country == "" {
		out = append(out, ReqCountry)
	}
	if b.Followers <= 0 {
		out = append(out, ReqFollowers)
	}
	if b.AvgViews <= 0 && b.ClaudeAvg() <= 0 {
		out = append(out, ReqAvgViews)
	}
	if !hasAdPrice && b.PriceReels <= 0 {
		out = append(out, ReqPrice)
	}
	return out
}
