package influence

import (
	"context"
	"testing"
)

const claudeBloggerCSV = "Instagram,Країна,Підписники,Сер. перегляди,ER,Claude: сер. перегляди,Claude: усього рілс,Claude: враховано,Claude: залітних,Claude: з,Claude: по,Claude: дата,Claude: примітка\n" +
	"olena,UA,12000,,3.5,4321.5,15,13,2,2026-10-01,2026-10-25,2026-10-26,без Reels-колаб\n" +
	"maria,UA,9000,7000,,6000,,,,,,,\n" +
	"iryna,UA,9000,5000,2,,,,,,,,\n"

func TestParseBloggersClaudeViews(t *testing.T) {
	rows, bad, err := ParseBloggers([]byte(claudeBloggerCSV))
	if err != nil || len(bad) != 0 || len(rows) != 3 {
		t.Fatalf("err %v, refused %+v, rows %d", err, bad, len(rows))
	}
	o := rows[0].Blogger
	cv := o.ClaudeViews
	if cv == nil || cv.Avg != 4321.5 || cv.N != 15 || cv.Used != 13 || cv.Cut != 2 || cv.Note != "без Reels-колаб" ||
		cv.From == nil || cv.From.Day() != 1 || cv.To == nil || cv.To.Day() != 25 || cv.At == nil || cv.At.Day() != 26 {
		t.Errorf("olena = %+v", cv)
	}
	if o.AvgViews != 0 || containsField(rows[0].Fields, "avgViews") || o.ER != 3.5 {
		t.Errorf("the plain columns: %+v, %v", o, rows[0].Fields)
	}
	if m := rows[1].Blogger; m.AvgViews != 7000 || m.ClaudeAvg() != 6000 {
		t.Errorf("maria = %+v", m)
	}
	if i := rows[2].Blogger; i.ClaudeViews != nil || i.AvgViews != 5000 {
		t.Errorf("iryna = %+v", i)
	}
}

func TestMergeBloggerClaudeViews(t *testing.T) {
	rows, _, err := ParseBloggers([]byte(claudeBloggerCSV))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		row    int
		stored float64
		want   float64
	}{
		{"the older export's copy goes", 0, 4321.5, 0},
		{"rounded by a save", 0, 4322, 0},
		{"a figure typed in OpsCore stays", 0, 9000, 9000},
		{"the manager's own stays", 1, 7000, 7000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := Blogger{Handle: "x", AvgViews: tc.stored}
			if !MergeBlogger(&card, rows[tc.row]) || card.AvgViews != tc.want || card.ClaudeAvg() == 0 {
				t.Errorf("card = %+v", card)
			}
			if MergeBlogger(&card, rows[tc.row]) {
				t.Error("the same row again is a change")
			}
			if MergeBlogger(&card, BloggerTransfer{}) || card.ClaudeAvg() == 0 {
				t.Error("a file without the columns cleared the reading")
			}
		})
	}
}

func TestExpectedViewsClaude(t *testing.T) {
	claude := func(avg float64) *ClaudeViews { return &ClaudeViews{Avg: avg} }
	past := []Ad{recPast("B1", "2026-09", 1000, 10000)}
	for _, tc := range []struct {
		name  string
		b     Blogger
		ads   []Ad
		views float64
		src   string
	}{
		{"history", Blogger{}, past, 10000, recViewsHistory},
		{"history a little above Claude's", Blogger{ClaudeViews: claude(7000)}, past, 10000, recViewsHistory},
		{"Claude's well under it", Blogger{ClaudeViews: claude(6999)}, past, 6999, recViewsClaudeLow},
		{"Claude's above it", Blogger{ClaudeViews: claude(50000)}, past, 10000, recViewsHistory},
		{"no history: Claude before the card", Blogger{AvgViews: 4000, ClaudeViews: claude(5000.4)}, nil, 5000, recViewsClaude},
		{"the card alone", Blogger{AvgViews: 4000}, nil, 4000, recViewsCard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if v, src, _ := expectedViews(tc.b, tc.ads); v != tc.views || src != tc.src {
				t.Errorf("got %v %q, want %v %q", v, src, tc.views, tc.src)
			}
		})
	}
}

func TestClaudeViewsStandForTheManagers(t *testing.T) {
	b := Blogger{Country: "UA", Followers: 5000, PriceReels: 1, ClaudeViews: &ClaudeViews{Avg: 1000}}
	if got := MissingFields(b, false); len(got) != 0 {
		t.Errorf("missing = %v", got)
	}
	if !criteriaMet(b) {
		t.Error("the selection reads the manager's views alone; Claude's do not fail it")
	}
}

func TestTransferClaudeViewsIsRepeatable(t *testing.T) {
	h := NewHandler(testRepo(t), nil)
	ctx := context.Background()
	old := "Instagram,Країна,Підписники,Сер. перегляди\nolena,UA,12000,4321.5\nmaria,UA,9000,7000\niryna,UA,9000,5000\n"
	if _, err := h.planBloggers(ctx, []byte(old), true); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{3, 0} {
		plan, err := h.planBloggers(ctx, []byte(claudeBloggerCSV), true)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Applied != want {
			t.Errorf("run %d applied %d, want %d: %+v", i+1, plan.Applied, want, plan.Rows)
		}
	}
	list, err := h.repo.ListBloggers(ctx, BloggerQuery{Text: "olena"})
	if err != nil || len(list) != 1 {
		t.Fatalf("err %v, %d cards", err, len(list))
	}
	if b := list[0]; b.AvgViews != 0 || b.ClaudeAvg() != 4321.5 || b.ClaudeViews.From == nil {
		t.Errorf("olena = %+v", b)
	}
}
