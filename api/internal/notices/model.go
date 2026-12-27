// Package notices takes notifications an external system (1C) raises about
// its own objects — "SKU back in stock", "SKU down to its minimum" — and
// delivers them to the people an admin named for that notice type: an inbox
// row each, and a Telegram message where the person has the bot linked.
//
// The sender names the event with a dedup key (SKU + warehouse + event); the
// same key arriving again within DedupWindow is a repeat and reaches nobody.
package notices

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// DedupWindow is how long a delivered dedup key swallows its repeats. It
// covers a re-run of 1C's scheduled job and a retry after a timeout, and
// keeps a stock level hovering at its threshold from paging people every
// pass; a real new crossing a day later reaches them again.
const DedupWindow = 24 * time.Hour

// Notice types. A new type is a new constant here plus its label in the web
// dictionaries (`admin.notices.types.*`); an unknown type is refused, so a
// typo on the 1C side shows up as an error rather than as silence.
const (
	TypeStockBackInStock = "stock_back_in_stock"
	TypeStockLow         = "stock_low"
	// TypeWorkstationCleanup is raised by OpsCore itself, not by 1C: the
	// daily check of the office PCs' cleanup runs (package workstations).
	TypeWorkstationCleanup = "workstation_cleanup"
)

// Types lists every notice type, in the order the admin screen shows them.
var Types = []string{TypeStockBackInStock, TypeStockLow, TypeWorkstationCleanup}

// KnownType reports whether typ is one of Types.
func KnownType(typ string) bool {
	for _, t := range Types {
		if t == typ {
			return true
		}
	}
	return false
}

// stockTypes are the types whose events carry Stock: their wording is
// OpsCore's, built from the data (see stockSubject / stockText).
var stockTypes = map[string]bool{TypeStockBackInStock: true, TypeStockLow: true}

// Field limits, in characters.
const (
	maxSKU       = 100
	maxName      = 300
	maxWarehouse = 200
	maxSubject   = 200
	maxText      = 2000
	maxObjectKey = 200
	maxURL       = 1000
	maxDedupKey  = 300
)

// Event is one notification as the sender raised it. A stock type carries
// Stock and no wording: Normalize writes Subject, Text and ObjectKey from it.
// Subject and Text are the sender's own only for a type without data.
type Event struct {
	Type      string `json:"type"`
	Subject   string `json:"subject"`
	Text      string `json:"text,omitempty"`
	ObjectKey string `json:"objectKey,omitempty"`
	URL       string `json:"url,omitempty"`
	DedupKey  string `json:"dedupKey"`
	Stock     *Stock `json:"stock,omitempty"`
}

// Stock is a stock crossing as 1C saw it: the product, the warehouse, what
// is left and the threshold it crossed.
type Stock struct {
	SKU       string   `json:"sku,omitempty"       bson:"sku,omitempty"`
	Name      string   `json:"name"                bson:"name"`
	Warehouse string   `json:"warehouse"           bson:"warehouse"`
	Available *float64 `json:"available"           bson:"available"`
	Threshold *float64 `json:"threshold"           bson:"threshold"`
	Day       string   `json:"day"                 bson:"day"`
}

// ErrInvalid wraps every validation failure; Invalid carries the field.
var ErrInvalid = errors.New("invalid notice")

// Invalid names the field an event was refused for and why.
type Invalid struct {
	Field  string `json:"field"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

func (e *Invalid) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }
func (e *Invalid) Unwrap() error { return ErrInvalid }

// Normalize trims the event's fields and checks them. For a stock type it
// checks Stock and writes the wording from it, over whatever subject, text
// and objectKey were sent; other types keep the sender's and drop Stock.
func (e Event) Normalize() (Event, error) {
	e.Type = strings.TrimSpace(e.Type)
	e.Subject = strings.TrimSpace(e.Subject)
	e.Text = strings.TrimSpace(e.Text)
	e.ObjectKey = strings.TrimSpace(e.ObjectKey)
	e.URL = strings.TrimSpace(e.URL)
	e.DedupKey = strings.TrimSpace(e.DedupKey)

	switch {
	case e.Type == "":
		return e, &Invalid{"type", "required", "type is required"}
	case !KnownType(e.Type):
		return e, &Invalid{"type", "unknown_type", "unknown notice type " + e.Type}
	case e.DedupKey == "":
		return e, &Invalid{"dedupKey", "required", "dedupKey is required"}
	}
	limits := []struct {
		name, val string
		max       int
	}{
		{"url", e.URL, maxURL},
		{"dedupKey", e.DedupKey, maxDedupKey},
	}
	if stockTypes[e.Type] {
		if e.Stock == nil {
			return e, &Invalid{"stock", "required", "stock is required for " + e.Type}
		}
		st, err := e.Stock.normalize()
		if err != nil {
			return e, err
		}
		e.Stock = &st
		e.Subject, e.Text, e.ObjectKey = stockSubject(e.Type, st), stockText(st), st.SKU
	} else {
		e.Stock = nil
		if e.Subject == "" {
			return e, &Invalid{"subject", "required", "subject is required"}
		}
		limits = append(limits, []struct {
			name, val string
			max       int
		}{
			{"subject", e.Subject, maxSubject},
			{"text", e.Text, maxText},
			{"objectKey", e.ObjectKey, maxObjectKey},
		}...)
	}
	for _, f := range limits {
		if utf8.RuneCountInString(f.val) > f.max {
			return e, &Invalid{f.name, "too_long", fmt.Sprintf("%s is longer than %d characters", f.name, f.max)}
		}
	}
	if e.URL != "" {
		u, err := url.Parse(e.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
			return e, &Invalid{"url", "invalid_url", "url must be an absolute http(s) link without credentials"}
		}
	}
	return e, nil
}

// normalize trims the stock fields and checks them.
func (s Stock) normalize() (Stock, error) {
	s.SKU = strings.TrimSpace(s.SKU)
	s.Name = strings.Join(strings.Fields(s.Name), " ")
	s.Warehouse = strings.Join(strings.Fields(s.Warehouse), " ")
	s.Day = strings.TrimSpace(s.Day)
	switch {
	case s.Name == "":
		return s, &Invalid{"stock.name", "required", "stock.name is required"}
	case s.Warehouse == "":
		return s, &Invalid{"stock.warehouse", "required", "stock.warehouse is required"}
	case s.Available == nil:
		return s, &Invalid{"stock.available", "required", "stock.available is required"}
	case s.Threshold == nil:
		return s, &Invalid{"stock.threshold", "required", "stock.threshold is required"}
	case s.Day == "":
		return s, &Invalid{"stock.day", "required", "stock.day is required"}
	}
	for _, f := range []struct {
		name, val string
		max       int
	}{
		{"stock.sku", s.SKU, maxSKU},
		{"stock.name", s.Name, maxName},
		{"stock.warehouse", s.Warehouse, maxWarehouse},
	} {
		if utf8.RuneCountInString(f.val) > f.max {
			return s, &Invalid{f.name, "too_long", fmt.Sprintf("%s is longer than %d characters", f.name, f.max)}
		}
	}
	if math.Abs(*s.Available) > 1e12 {
		return s, &Invalid{"stock.available", "invalid_number", "stock.available is out of range"}
	}
	if *s.Threshold < 0 || *s.Threshold > 1e12 {
		return s, &Invalid{"stock.threshold", "invalid_number", "stock.threshold must be a number from 0"}
	}
	if _, err := time.Parse(time.DateOnly, s.Day); err != nil {
		return s, &Invalid{"stock.day", "invalid_date", "stock.day must be a date YYYY-MM-DD"}
	}
	return s, nil
}

// Status is what became of one event.
type Status string

const (
	// StatusDelivered — the recipients got an inbox row (and Telegram).
	StatusDelivered Status = "delivered"
	// StatusDuplicate — the dedup key was delivered within DedupWindow.
	StatusDuplicate Status = "duplicate"
	// StatusNoRecipients — nobody is set for the type; nothing is kept, so
	// the same event sent after recipients are set is delivered.
	StatusNoRecipients Status = "no_recipients"
	// StatusDryRun — validated only (?dryRun).
	StatusDryRun Status = "dry_run"
)

// Outcome is the answer for one event, in the order they were sent.
type Outcome struct {
	DedupKey   string `json:"dedupKey"`
	Status     Status `json:"status"`
	Recipients int    `json:"recipients"`
}

// Record is the stored trace of a dedup key: the last delivered event and
// how often it came back.
type Record struct {
	DedupKey   string     `bson:"_id"                       json:"dedupKey"`
	Type       string     `bson:"type"                      json:"type"`
	Subject    string     `bson:"subject"                   json:"subject"`
	Text       string     `bson:"text,omitempty"            json:"text,omitempty"`
	ObjectKey  string     `bson:"object_key,omitempty"      json:"objectKey,omitempty"`
	URL        string     `bson:"url,omitempty"             json:"url,omitempty"`
	Stock      *Stock     `bson:"stock,omitempty"           json:"stock,omitempty"`
	Recipients []string   `bson:"recipients,omitempty"      json:"recipients,omitempty"`
	FirstAt    time.Time  `bson:"first_at"                  json:"firstAt"`
	LastAt     time.Time  `bson:"last_at"                   json:"lastAt"`
	SeenAt     time.Time  `bson:"seen_at"                   json:"seenAt"`
	Delivered  int        `bson:"delivered"                 json:"delivered"`
	Repeats    int        `bson:"repeats,omitempty"         json:"repeats,omitempty"`
	RepeatAt   *time.Time `bson:"repeat_at,omitempty"       json:"repeatAt,omitempty"`
}
