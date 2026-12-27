package onecsync

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// checkBatch only touches the ResponseWriter, so a zero-value Handler is
// enough — no Mongo needed to prove the guard fires at the right size.
func TestCheckBatch(t *testing.T) {
	tests := []struct {
		name     string
		got      int
		max      int
		wantPass bool
	}{
		{"under the cap", 99, 100, true},
		{"exactly at the cap", 100, 100, true},
		{"one over the cap", 101, 100, false},
		{"far over the cap", 5000, 2000, false},
		{"empty batch passes here (emptiness is decodeRows' job)", 0, 100, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var h Handler
			rec := httptest.NewRecorder()

			if got := h.checkBatch(rec, tc.got, tc.max); got != tc.wantPass {
				t.Fatalf("checkBatch(%d, %d) = %v, want %v", tc.got, tc.max, got, tc.wantPass)
			}
			if tc.wantPass {
				if rec.Body.Len() != 0 {
					t.Fatalf("a passing check must not write a response, got %s", rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", rec.Code)
			}
			var body struct {
				Code    string `json:"code"`
				Details struct {
					Max int `json:"max"`
					Got int `json:"got"`
				} `json:"details"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode error body: %v", err)
			}
			if body.Code != "batch_too_large" {
				t.Fatalf("code = %q, want batch_too_large", body.Code)
			}
			// The caller needs both numbers to know how to split the payload.
			if body.Details.Max != tc.max || body.Details.Got != tc.got {
				t.Fatalf("details = {max:%d got:%d}, want {max:%d got:%d}",
					body.Details.Max, body.Details.Got, tc.max, tc.got)
			}
		})
	}
}

// The employee cap has to stay below what the request timeout allows: bcrypt
// at cost 12 measures ~230ms per new account, against a 30s server timeout.
// If someone raises this, the arithmetic should fail here first.
func TestEmployeeBatchCapFitsRequestTimeout(t *testing.T) {
	const (
		bcryptMillis   = 230
		timeoutMillis  = 30_000
		safetyFraction = 0.8 // leave room for Mongo round-trips
	)
	worstCase := maxEmployeeBatch * bcryptMillis
	budget := int(timeoutMillis * safetyFraction)
	if worstCase > budget {
		t.Fatalf("maxEmployeeBatch=%d implies %dms of hashing, over the %dms budget "+
			"(30s request timeout at 80%%) — a full batch of new accounts would time out mid-import",
			maxEmployeeBatch, worstCase, budget)
	}
}

func TestDecodeRowsAcceptsBatches(t *testing.T) {
	// The shapes the docs promise: one row, a list, and an OData response.
	single := `{"Ref_Key":"a","Description":"IT"}`
	list := `[{"Ref_Key":"a"},{"Ref_Key":"b"},{"Ref_Key":"c"}]`
	odata := `{"odata.metadata":"x","value":[{"Ref_Key":"a"},{"Ref_Key":"b"}]}`

	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"single object": {single, 1},
		"array":         {list, 3},
		"odata wrapper": {odata, 2},
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := decodeRows[wireUnit](json.RawMessage(tc.body))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if len(rows) != tc.want {
				t.Fatalf("got %d rows, want %d", len(rows), tc.want)
			}
		})
	}

	t.Run("a large list decodes without special handling", func(t *testing.T) {
		var b strings.Builder
		b.WriteByte('[')
		for i := 0; i < 2000; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{"Ref_Key":"ref-`)
			b.WriteString(itoa(i))
			b.WriteString(`"}`)
		}
		b.WriteByte(']')

		rows, err := decodeRows[wireUnit](json.RawMessage(b.String()))
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(rows) != 2000 {
			t.Fatalf("got %d rows, want 2000", len(rows))
		}
		if rows[1999].RefKey != "ref-1999" {
			t.Fatalf("last row = %q, want ref-1999", rows[1999].RefKey)
		}
	})
}

// The access list replaces what is stored, so a doubtful list must be refused
// whole, before anything is applied. Zero-value Handler: reaching the store or
// the log here would panic, which is itself the assertion.
func TestSetPaymentRequestAccessRejectsDoubtfulLists(t *testing.T) {
	tests := []struct {
		name, body, wantCode string
		wantStatus           int
	}{
		{"empty list without confirmation", `{"employees":[]}`, "empty_access_list", http.StatusUnprocessableEntity},
		{"missing list", `{}`, "empty_access_list", http.StatusUnprocessableEntity},
		{"blank ref", `{"employees":["a"," "]}`, "invalid_access_list", http.StatusUnprocessableEntity},
		{"not JSON", `nope`, "invalid_json", http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var h Handler
			req := httptest.NewRequest(http.MethodPost, "/payment-request-access", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			h.SetPaymentRequestAccess(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.wantStatus, rec.Body)
			}
			if !strings.Contains(rec.Body.String(), tc.wantCode) {
				t.Errorf("body %s, want code %s", rec.Body, tc.wantCode)
			}
		})
	}
}
