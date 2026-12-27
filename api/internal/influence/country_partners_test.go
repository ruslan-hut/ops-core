package influence

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/sections"
)

func TestMergePartnerRows(t *testing.T) {
	stamp := "2026-10-27T13:00:00.000Z"
	stored := countryPartner{ID: "cp1", Country: "UA", Name: "Name", Shop: "Shop", Contact: true, Notified: true, NotifiedAt: stamp, CreatedAt: stamp}
	cleared := stored
	cleared.Notified, cleared.NotifiedAt = false, ""
	renamed := stored
	renamed.Shop = "New"
	for _, tc := range []struct {
		name  string
		cells map[string]string
		want  countryPartner
		bad   bool
	}{
		{"blank", map[string]string{}, stored, false},
		{"rename", map[string]string{"магазин": "New", "партнер": ""}, renamed, false},
		{"false clears date", map[string]string{"повідомили": "ні"}, cleared, false},
		{"same instant", map[string]string{"дата повідомлення": "2026-10-27T15:00:00+02:00"}, stored, false},
		{"invalid flag", map[string]string{"контакт": "?"}, stored, true},
		{"invalid date", map[string]string{"додано": "tomorrow"}, stored, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			get := func(k string) string { return tc.cells[k] }
			got, _, err := mergePartnerRow(stored, get)
			if (err != nil) != tc.bad || (!tc.bad && got != tc.want) {
				t.Fatalf("got %+v, %v", got, err)
			}
			if !tc.bad {
				again, _, err := mergePartnerRow(got, get)
				if err != nil || again != got {
					t.Fatalf("repeated merge: %+v, %v", again, err)
				}
			}
		})
	}
}

func TestPartnerNotificationTime(t *testing.T) {
	card := countryPartner{}
	for _, tc := range []struct {
		flag      bool
		now, want string
	}{
		{true, "first", "first"}, {true, "later", "first"}, {false, "clear", ""}, {true, "again", "again"},
	} {
		partnerPatch{Notified: &tc.flag}.merge(&card, tc.now)
		if card.Notified != tc.flag || card.NotifiedAt != tc.want {
			t.Fatalf("got %+v at %s", card, tc.now)
		}
	}
}

func TestPartnerSectionAccess(t *testing.T) {
	gate := sections.Require(sections.NewService(nil, nil), sections.Influence)
	h := gate(http.HandlerFunc((&Handler{}).CountryPartners))
	for _, role := range []string{"employee", "chief", "admin"} {
		for _, method := range []string{"GET", "POST", "PATCH", "DELETE"} {
			req := httptest.NewRequest(method, "/influence/countries/UA/partners", nil)
			req = req.WithContext(httpx.WithClaims(context.Background(), &httpx.Claims{UserID: "outside", SystemRole: role}))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != 403 {
				t.Fatalf("%s %s: %d", role, method, w.Code)
			}
		}
	}
}
