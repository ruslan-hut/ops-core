package onecsync

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
)

// The payloads below are the real shapes from the 1C export, kept verbatim
// (Cyrillic keys, zero-GUIDs, year-1 null dates, empty strings) so this
// test fails if the mapping ever stops accepting what 1C actually sends.

const sampleUnit = `{
	"Ref_Key": "88dff5aa-7474-11f0-b813-020000018000",
	"Parent_Key": "00000000-0000-0000-0000-000000000000",
	"Description": "IT-відділ",
	"Руководитель": null
}`

const sampleAssignment = `{
	"Period": "2026-07-13T00:00:00",
	"Фирма_Key": "00000000-0000-0000-0000-000000000000",
	"Сотрудник_Key": "dfeec4c1-7f61-11f1-9d9b-02000039a0b3",
	"Склад_Key": "bf1eb483-e872-11ef-b803-020000018000",
	"Должность_Key": "027d14f0-78e5-11f0-b814-020000018000",
	"Актуальность": true,
	"Совместитель": false
}`

const sampleEmployee = `{
	"Ref_Key": "731d95ef-dedb-11e9-b6de-020000010d00",
	"Description": "Тимченко",
	"Адрес": "",
	"ДатаРождения": "0001-01-01T00:00:00",
	"Емейл": "",
	"Имя": "",
	"Инвалид": false,
	"ИНН": "",
	"КоличествоЛьгот": 0,
	"Отчество": "",
	"Паспорт": "",
	"Пол": "",
	"Совместитель": false,
	"Телефон": "",
	"Фамилия": "Тимченко",
	"Дети": []
}`

func TestDecodeSampleUnit(t *testing.T) {
	rows, err := decodeRows[wireUnit](json.RawMessage(sampleUnit))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(rows))
	}

	u, err := rows[0].toUnit(time.Now().UTC())
	if err != nil {
		t.Fatalf("toUnit: %v", err)
	}
	if u.ID != "88dff5aa-7474-11f0-b813-020000018000" {
		t.Fatalf("ID = %q", u.ID)
	}
	// The whole point of normRef: 1C's zero-GUID must become "" so the
	// rest of the codebase can use a plain emptiness check.
	if u.ParentID != "" {
		t.Fatalf("ParentID = %q, want empty (zero-GUID normalised)", u.ParentID)
	}
	if u.Kind != orgstructure.KindDepartment {
		t.Fatalf("Kind = %q, want department for a parentless row", u.Kind)
	}
	if u.Name != "IT-відділ" {
		t.Fatalf("Name = %q", u.Name)
	}
	// `Руководитель: null` on a department row means "not a chief post".
	if u.IsChiefPosition {
		t.Fatal("a department row must not be flagged as a chief position")
	}
	if !u.Active {
		t.Fatal("an upserted unit must be active")
	}
}

// The chief post: same entity, `Руководитель: true`, parented to its
// department. Getting this wrong means no department has a head.
func TestDecodeChiefPositionRow(t *testing.T) {
	const chief = `{
		"Ref_Key": "def8ed39-78e5-11f0-b814-020000018000",
		"Parent_Key": "88dff5aa-7474-11f0-b813-020000018000",
		"Description": "Керівник IT-відділу",
		"Руководитель": true
	}`
	rows, err := decodeRows[wireUnit](json.RawMessage(chief))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	u, err := rows[0].toUnit(time.Now().UTC())
	if err != nil {
		t.Fatalf("toUnit: %v", err)
	}
	if !u.IsChiefPosition {
		t.Fatal("Руководитель:true must mark the row as its department's chief post")
	}
	if u.ParentID != "88dff5aa-7474-11f0-b813-020000018000" {
		t.Fatalf("ParentID = %q, want the department", u.ParentID)
	}
	if u.Kind != orgstructure.KindPosition {
		t.Fatalf("Kind = %q, want position for a parented row", u.Kind)
	}
}

func TestDecodeSampleAssignment(t *testing.T) {
	rows, err := decodeRows[wireAssignment](json.RawMessage(sampleAssignment))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	a, err := rows[0].toAssignment(time.Now().UTC())
	if err != nil {
		t.Fatalf("toAssignment: %v", err)
	}
	if a.EmployeeRef != "dfeec4c1-7f61-11f1-9d9b-02000039a0b3" {
		t.Fatalf("EmployeeRef = %q", a.EmployeeRef)
	}
	if a.PositionRef != "027d14f0-78e5-11f0-b814-020000018000" {
		t.Fatalf("PositionRef = %q", a.PositionRef)
	}
	if a.ID != orgstructure.AssignmentID(a.EmployeeRef, a.PositionRef) {
		t.Fatalf("ID = %q, want the composite key", a.ID)
	}
	if !a.Actual || a.PartTime {
		t.Fatalf("Actual = %v, PartTime = %v", a.Actual, a.PartTime)
	}
	// 1C sends a naive local timestamp, not RFC3339 with an offset.
	want := time.Date(2026, 7, 13, 0, 0, 0, 0, time.UTC)
	if !a.Period.Equal(want) {
		t.Fatalf("Period = %v, want %v", a.Period, want)
	}
}

func TestDecodeSampleEmployee(t *testing.T) {
	rows, err := decodeRows[wireEmployee](json.RawMessage(sampleEmployee))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	emp, err := rows[0].normalise()
	if err != nil {
		t.Fatalf("normalise: %v", err)
	}
	if emp.Ref != "731d95ef-dedb-11e9-b6de-020000010d00" {
		t.Fatalf("Ref = %q", emp.Ref)
	}
	// Only Фамилия is populated in the real sample, so the composed name
	// is just the surname — and must not carry stray separators.
	if emp.Name != "Тимченко" {
		t.Fatalf("Name = %q, want %q", emp.Name, "Тимченко")
	}
	if emp.Email != "" {
		t.Fatalf("Email = %q, want empty — this is the no_login case", emp.Email)
	}
	// Year 1 is 1C's null date and must not become a real birthday.
	if !emp.BirthDate.IsZero() {
		t.Fatalf("BirthDate = %v, want zero for 1C's 0001-01-01 null", emp.BirthDate)
	}
}

func TestNamePartsAndDisplayName(t *testing.T) {
	tests := []struct {
		name                string
		in                  wireEmployee
		last, first, middle string
		display             string
	}{
		{
			"all three parts: first name then surname, patronymic left out",
			wireEmployee{Surname: "Тимченко", FirstName: "Олена", Patronymic: "Іванівна", Description: "ignored"},
			"Тимченко", "Олена", "Іванівна", "Олена Тимченко",
		},
		{
			"surname and first name only",
			wireEmployee{Surname: "Тимченко", FirstName: "Олена"},
			"Тимченко", "Олена", "", "Олена Тимченко",
		},
		{
			"blank fields, full Description: recovered from it",
			wireEmployee{Description: "Артеменко Ксенія Андріївна"},
			"Артеменко", "Ксенія", "Андріївна", "Ксенія Артеменко",
		},
		{
			"only Фамилия set, full Description: the explicit surname wins",
			wireEmployee{Surname: "Артеменко", Description: "Артеменко Ксенія Андріївна"},
			"Артеменко", "Ксенія", "Андріївна", "Ксенія Артеменко",
		},
		{
			"only Фамилия, one-word Description (the real sample): surname alone",
			wireEmployee{Surname: "Тимченко", Description: "Тимченко"},
			"Тимченко", "", "", "Тимченко",
		},
		{
			"two-word Description is ambiguous: kept as sent",
			wireEmployee{Description: "Тимченко Олена"},
			"", "", "", "Тимченко Олена",
		},
		{
			"whitespace-only parts are dropped, not joined",
			wireEmployee{Surname: "Тимченко", FirstName: "   ", Patronymic: ""},
			"Тимченко", "", "", "Тимченко",
		},
		{
			"everything blank yields empty rather than spaces",
			wireEmployee{},
			"", "", "", "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			last, first, middle := nameParts(tc.in)
			if last != tc.last || first != tc.first || middle != tc.middle {
				t.Fatalf("nameParts = %q %q %q, want %q %q %q", last, first, middle, tc.last, tc.first, tc.middle)
			}
			if got := displayName(first, last, tc.in.Description); got != tc.display {
				t.Fatalf("displayName = %q, want %q", got, tc.display)
			}
		})
	}
}

func TestDecodeRowsShapes(t *testing.T) {
	t.Run("array of rows", func(t *testing.T) {
		raw := json.RawMessage("[" + sampleUnit + "," + sampleUnit + "]")
		rows, err := decodeRows[wireUnit](raw)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(rows) != 2 {
			t.Fatalf("got %d rows, want 2", len(rows))
		}
	})

	t.Run("OData value wrapper is unwrapped", func(t *testing.T) {
		raw := json.RawMessage(`{"odata.metadata":"x","value":[` + sampleUnit + `]}`)
		rows, err := decodeRows[wireUnit](raw)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(rows) != 1 || rows[0].Description != "IT-відділ" {
			t.Fatalf("rows = %+v", rows)
		}
	})

	t.Run("unknown 1C columns are tolerated", func(t *testing.T) {
		// Сотрудники carries a dozen fields we don't model; a new one
		// appearing upstream must not reject the payload.
		if _, err := decodeRows[wireEmployee](json.RawMessage(sampleEmployee)); err != nil {
			t.Fatalf("decode: %v", err)
		}
	})

	t.Run("empty shapes are reported", func(t *testing.T) {
		for _, raw := range []string{"", "null", "[]"} {
			if _, err := decodeRows[wireUnit](json.RawMessage(raw)); !errors.Is(err, ErrEmptyPayload) {
				t.Fatalf("decodeRows(%q) err = %v, want ErrEmptyPayload", raw, err)
			}
		}
	})

	t.Run("malformed json is an error", func(t *testing.T) {
		if _, err := decodeRows[wireUnit](json.RawMessage("{oops")); err == nil {
			t.Fatal("want an error for malformed JSON")
		}
	})
}

func TestToUnitRequiresRef(t *testing.T) {
	_, err := wireUnit{Description: "no ref"}.toUnit(time.Now())
	if err == nil {
		t.Fatal("a row without Ref_Key must be rejected — it has no identity to upsert on")
	}
	// A zero-GUID Ref_Key is the same as none.
	_, err = wireUnit{RefKey: orgstructure.ZeroGUID}.toUnit(time.Now())
	if err == nil {
		t.Fatal("a zero-GUID Ref_Key must be rejected")
	}
}

func TestToAssignmentRequiresBothKeys(t *testing.T) {
	now := time.Now()
	if _, err := (wireAssignment{Position: "p"}).toAssignment(now); err == nil {
		t.Fatal("want an error when Сотрудник_Key is missing")
	}
	if _, err := (wireAssignment{Employee: "e"}).toAssignment(now); err == nil {
		t.Fatal("want an error when Должность_Key is missing")
	}
}

func TestParseOneCTime(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want time.Time
	}{
		{"1C naive local timestamp", "2026-07-13T00:00:00", time.Date(2026, 7, 13, 0, 0, 0, 0, time.UTC)},
		{"date only", "2026-07-13", time.Date(2026, 7, 13, 0, 0, 0, 0, time.UTC)},
		{"RFC3339 with zone", "2026-07-13T10:30:00Z", time.Date(2026, 7, 13, 10, 30, 0, 0, time.UTC)},
		{"1C null date", "0001-01-01T00:00:00", time.Time{}},
		{"empty", "", time.Time{}},
		{"unparseable degrades to zero rather than failing the import", "not a date", time.Time{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseOneCTime(tc.in); !got.Equal(tc.want) {
				t.Fatalf("parseOneCTime(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormRef(t *testing.T) {
	if got := normRef("  " + orgstructure.ZeroGUID + " "); got != "" {
		t.Fatalf("normRef(zero-GUID) = %q, want empty", got)
	}
	if got := normRef("  abc  "); got != "abc" {
		t.Fatalf("normRef = %q, want trimmed", got)
	}
}
