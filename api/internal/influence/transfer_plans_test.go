package influence

import (
	"slices"
	"strings"
	"testing"
)

// pultPlansHeader is the header of «3 плани» in the pult's export since
// 15.12.2026 (T966a0143).
const pultPlansHeader = "Місяць,Країна,Перегляди,Бюджет,Валюта,Блогерів,Ціна перегляду (план),Порядок," +
	"Наразі: блогерів,Наразі: перегляди,Наразі: формат,Наразі: витрати,Факт: блогерів,Факт: перегляди,Факт: витрачено"

func TestParsePlansPultColumns(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		want   PlanRow
		order  int
		fields []string
		reason string
	}{
		{
			name:   "every column",
			file:   pultPlansHeader + "\n2027-01,GB,400000,60000,UAH,20,0.145,2,15,300000,mixed,45000,12,250000,41000\n",
			want:   PlanRow{Reach: 400000, Budget: 60000, CPV: 0.145, Count: 20, SCount: 15, SReach: 300000, SFmt: "mixed", SBudget: 45000, FCount: 12, FReach: 250000, FBudget: 41000},
			order:  2,
			fields: []string{"reach", "budget", "count", "cpv", "sCount", "sReach", "sBudget", "fCount", "fReach", "fBudget", "sFmt", "order"},
		},
		{
			name:   "empty is not zero",
			file:   pultPlansHeader + "\n2027-01,ES,,,UAH,20,,,,,,,,,\n",
			want:   PlanRow{Count: 20},
			fields: []string{"count"},
		},
		{
			name:   "columns in another order",
			file:   "Факт: перегляди,Наразі: перегляди,Ціна перегляду (план),Перегляди,Наразі: блогерів,Блогерів,Країна,Місяць\n7,6,0.2,5,4,3,DE,2027-02\n",
			want:   PlanRow{Reach: 5, CPV: 0.2, Count: 3, SCount: 4, SReach: 6, FReach: 7},
			fields: []string{"reach", "count", "cpv", "sCount", "sReach", "fReach"},
		},
		{
			name:   "the old five columns",
			file:   "Місяць,Країна,Перегляди,Бюджет,Валюта\n2026-09,PL,500 000,12000,PLN\n",
			want:   PlanRow{Reach: 500000, Budget: 12000},
			fields: []string{"reach", "budget"},
		},
		{
			name:   "an unknown format",
			file:   pultPlansHeader + "\n2027-01,GB,1,,,,,,,,free,,,,\n",
			reason: "unknown format",
		},
		{
			name:   "an order that is no place",
			file:   pultPlansHeader + "\n2027-01,GB,1,,,,,0,,,,,,,\n",
			reason: "order",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows, bad, _, err := ParsePlans([]byte(c.file))
			if err != nil {
				t.Fatal(err)
			}
			if c.reason != "" {
				if len(rows) != 0 || len(bad) != 1 || !strings.Contains(bad[0].Reason, c.reason) {
					t.Fatalf("rows %+v, bad %+v; want one skip for %q", rows, bad, c.reason)
				}
				return
			}
			if len(rows) != 1 || len(bad) != 0 {
				t.Fatalf("rows %+v, bad %+v", rows, bad)
			}
			if rows[0].Row != c.want || rows[0].Order != c.order {
				t.Errorf("row %+v order %d; want %+v order %d", rows[0].Row, rows[0].Order, c.want, c.order)
			}
			if !slices.Equal(rows[0].Fields, c.fields) {
				t.Errorf("fields %v; want %v", rows[0].Fields, c.fields)
			}
		})
	}
}

func TestPultPlansFileIsPlans(t *testing.T) {
	got, _ := looksLike(strings.Split(pultPlansHeader, ","))
	if got != TransferPlans {
		t.Errorf("the pult's plans header looks like %q", got)
	}
}

func TestMergePlanRowKeepsWhatTheFileLeavesEmpty(t *testing.T) {
	dst := PlanRow{Reach: 1, SFmt: "paid", FBudget: 9}
	src := PlanTransfer{Row: PlanRow{Count: 20, SFmt: "barter"}, Fields: []string{"count", "sFmt", "order"}, Order: 1}
	if !MergePlanRow(&dst, src) {
		t.Fatal("nothing changed")
	}
	if want := (PlanRow{Reach: 1, Count: 20, SFmt: "barter", FBudget: 9}); dst != want {
		t.Errorf("got %+v; want %+v", dst, want)
	}
	if MergePlanRow(&dst, src) {
		t.Error("the same row twice should change nothing")
	}
}

func TestMergePlanOrder(t *testing.T) {
	cases := []struct {
		name   string
		stored []string
		rows   []PlanTransfer
		want   []string
	}{
		{"file numbers all", nil, []PlanTransfer{{Country: "DE", Order: 3}, {Country: "GB", Order: 1}, {Country: "ES", Order: 2}}, []string{"GB", "ES", "DE"}},
		{"file numbers none", []string{"PL", "CZ"}, []PlanTransfer{{Country: "DE"}}, []string{"PL", "CZ"}},
		{"stored rest after", []string{"PL", "GB", "CZ"}, []PlanTransfer{{Country: "CZ", Order: 1}, {Country: "GB", Order: 2}}, []string{"CZ", "GB", "PL"}},
	}
	for _, c := range cases {
		if got := MergePlanOrder(c.stored, c.rows); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v; want %v", c.name, got, c.want)
		}
	}
}

// What a month loses to a file: the stored countries the file doesn't name
// for it. A row that names the country keeps it, however little it says.
func TestPlanDrops(t *testing.T) {
	stored := map[string]PlanRow{"ES": {Budget: 1}, "PL": {Budget: 1}, "UA": {Budget: 1}, "FR": {}}
	head := "Місяць,Країна,Перегляди,Бюджет,Валюта\n"
	cases := []struct {
		name string
		file string
		want []string
	}{
		{"the month without two countries", head + "2026-12,ES,1,1,UAH\n2026-12,PL,1,1,UAH\n", []string{"FR", "UA"}},
		{"every country named", head + "2026-12,ES,1,,\n2026-12,PL,1,,\n2026-12,UA,1,,\n2026-12,FR,1,,\n", nil},
		{"a row that says nothing keeps its country", head + "2026-12,ES,1,,\n2026-12,PL,,,\n2026-12,UA,,,\n2026-12,FR,,,\n", nil},
		{"a skipped row keeps its country", head + "2026-12,ES,1,,\n2026-12,PL,1,,XXX\n", []string{"FR", "UA"}},
		{"an unreadable country drops nothing", head + "2026-12,ES,1,,\n2026-12,1,1,,\n", nil},
		{"another month only", head + "2027-01,ES,1,,\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, named, err := ParsePlans([]byte(c.file))
			if err != nil {
				t.Fatal(err)
			}
			if got := PlanDrops(stored, named["2026-12"]); !slices.Equal(got, c.want) {
				t.Errorf("drops %v; want %v", got, c.want)
			}
		})
	}
}
