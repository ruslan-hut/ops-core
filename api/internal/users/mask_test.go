package users

import (
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

func TestMaskedFor(t *testing.T) {
	born := time.Date(1990, 1, 2, 0, 0, 0, 0, time.UTC)
	row := userRow{
		User: auth.User{Email: "a@x", Name: "A", Position: "Dev", Phone: "+1", Address: "home", BirthDate: &born, HireDate: &born,
			ContractType: "c", EmergencyName: "E", EmergencyPhone: "+2", EmergencyRelation: "R",
			TelegramChatID: "9", TelegramUsername: "tg", ExtraUnits: []string{"z"}, LastSeenAt: &born},
		DepartmentID: "u1", DepartmentName: "Unit", ChiefName: "Boss",
		Posts: []postRow{{DepartmentID: "u1"}, {DepartmentID: "u2", Secondary: true}},
	}
	for name, c := range map[string]struct {
		claims *httpx.Claims
		full   bool
	}{
		"admin":                  {&httpx.Claims{Email: "r@x", SystemRole: auth.SysAdmin}, true},
		"the person":             {&httpx.Claims{Email: "A@x"}, true},
		"chief of the unit":      {&httpx.Claims{Email: "c@x", Scope: []string{"u1"}}, true},
		"chief of a second post": {&httpx.Claims{Email: "c@x", Scope: []string{"u2"}}, true},
		"chief elsewhere":        {&httpx.Claims{Email: "c@x", Scope: []string{"u9"}}, false},
		"team lead of the unit":  {&httpx.Claims{Email: "l@x", Lead: []string{"u1"}}, false},
		"colleague":              {&httpx.Claims{Email: "b@x", UnitID: "u1"}, false},
		"nobody":                 {nil, false},
	} {
		got := row.maskedFor(c.claims)
		if got.Name != "A" || got.Email != "a@x" || got.DepartmentName != "Unit" || got.ChiefName != "Boss" || got.Position != "Dev" {
			t.Errorf("%s: directory fields lost: %+v", name, got)
		}
		hidden := got.Phone == "" && got.Address == "" && got.BirthDate == nil && got.HireDate == nil && got.ContractType == "" &&
			got.EmergencyName == "" && got.EmergencyPhone == "" && got.EmergencyRelation == "" &&
			got.TelegramChatID == "" && got.TelegramUsername == "" && got.ExtraUnits == nil
		shown := got.Phone == "+1" && got.Address == "home" && got.BirthDate != nil && got.EmergencyPhone == "+2"
		if (got.LastSeenAt != nil) != (name == "admin") {
			t.Errorf("%s: last seen shown = %v, want only to an admin", name, got.LastSeenAt != nil)
		}
		if c.full && !shown {
			t.Errorf("%s: should see the card: %+v", name, got)
		}
		if !c.full && !hidden {
			t.Errorf("%s: should not see the card: %+v", name, got)
		}
	}
	if row.Phone != "+1" {
		t.Error("masking changed the original row")
	}
}
