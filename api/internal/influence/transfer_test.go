package influence

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

const bloggerCSV = `Instagram,Ім'я,Статус,Тип,Країна,Промокод,Підписники,Сер. перегляди,Валюта,Ціна співпраці,Досвід,Оцінка менеджера,Нотатки,Отримувач,Телефон,Адреса
@Nails.By_Olena,Олена,Активний,Блогер,PL,olena10,12 000,4 500,PLN,"350,50",ТОП контент,4,перша,Olena K.,+48600000000,ul. Testowa 1
mania.nails,Марія,Перемовини,Майстер,CZ,,8000,,EUR,,,,,,,
,,,,,,,,,,,,,,,
`

func TestParseBloggers(t *testing.T) {
	rows, bad, err := ParseBloggers([]byte(bloggerCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) != 0 {
		t.Fatalf("unexpected refusals: %+v", bad)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2 (the blank line is not a row)", len(rows))
	}

	first := rows[0]
	if first.Handle != "nails.by_olena" || first.Blogger.Name != "Олена" {
		t.Errorf("got %+v", first.Blogger)
	}
	if first.Blogger.Status != BloggerStatusActive || first.Blogger.Type != BloggerTypeBlogger || first.Blogger.Quality != QualityTop {
		t.Errorf("human spellings should map onto codes: %+v", first.Blogger)
	}
	if first.Blogger.Followers != 12000 || first.Blogger.AvgViews != 4500 || first.Blogger.PriceReels != 350.50 {
		t.Errorf("numbers: %+v", first.Blogger)
	}
	if first.Blogger.PromoCode != "OLENA10" || first.Blogger.Country != "PL" {
		t.Errorf("normalisation: %+v", first.Blogger)
	}
	if first.Shipping.Name != "Olena K." || first.Shipping.Addr != "ul. Testowa 1" {
		t.Errorf("shipping: %+v", first.Shipping)
	}
	if !contains(first.Fields, "shipping") || !contains(first.Fields, "rating") {
		t.Errorf("fields = %v", first.Fields)
	}

	// The second row leaves most cells empty: those fields must not be in
	// the list at all, which is what stops them clearing anything.
	second := rows[1]
	if contains(second.Fields, "priceReels") || contains(second.Fields, "avgViews") || contains(second.Fields, "shipping") {
		t.Errorf("empty cells became fields: %v", second.Fields)
	}
	if !contains(second.Fields, "followers") || second.Blogger.Followers != 8000 {
		t.Errorf("second row: %+v / %v", second.Blogger, second.Fields)
	}
}

// A row the import cannot trust is reported with a reason; the rest of the
// file still goes through.
func TestParseBloggersRefusesBadRows(t *testing.T) {
	csv := "Instagram,Статус,Країна,Промокод\n" +
		"ok.one,Активний,PL,GOOD1\n" +
		"bad handle!,Активний,PL,\n" +
		"ok.two,Нежданчик,PL,\n" +
		"ok.three,,POLAND,\n" +
		"ok.four,,PL,no spaces\n"
	rows, bad, err := ParseBloggers([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Handle != "ok.one" {
		t.Fatalf("rows = %+v", rows)
	}
	if len(bad) != 4 {
		t.Fatalf("bad = %+v", bad)
	}
	for _, r := range bad {
		if r.Action != ActionSkip || r.Reason == "" {
			t.Errorf("a refusal needs a reason: %+v", r)
		}
	}
}

func TestParseBloggersNeedsAHandleColumn(t *testing.T) {
	if _, _, err := ParseBloggers([]byte("Ім'я,Країна\nОлена,PL\n")); err != ErrTransferNoKeyColumn {
		t.Fatalf("err = %v", err)
	}
}

// Tab-separated is what a paste out of Google Sheets gives.
func TestParseBloggersReadsTSV(t *testing.T) {
	rows, _, err := ParseBloggers([]byte("Instagram\tІм'я\tКраїна\nolena\tОлена\tPL\n"))
	if err != nil || len(rows) != 1 || rows[0].Blogger.Name != "Олена" {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
}

// The rule the whole transfer rests on: a blank cell never clears a value.
func TestMergeBloggerKeepsWhatTheSheetDoesNotSay(t *testing.T) {
	card := Blogger{
		Handle: "olena", Name: "Олена", Country: "PL", Notes: "дзвонити зранку",
		PriceReels: 350, Followers: 12000,
	}
	rows, _, err := ParseBloggers([]byte("Instagram,Країна,Підписники\nolena,CZ,13000\n"))
	if err != nil {
		t.Fatal(err)
	}

	if !MergeBlogger(&card, rows[0]) {
		t.Fatal("a changed country and follower count is a change")
	}
	if card.Country != "CZ" || card.Followers != 13000 {
		t.Errorf("the sheet's values should win: %+v", card)
	}
	if card.Name != "Олена" || card.Notes != "дзвонити зранку" || card.PriceReels != 350 {
		t.Errorf("blank cells cleared data: %+v", card)
	}
}

// Running the same file twice is the documented way to catch up, so the
// second run must change nothing.
func TestMergeBloggerIsRepeatable(t *testing.T) {
	rows, _, err := ParseBloggers([]byte(bloggerCSV))
	if err != nil {
		t.Fatal(err)
	}
	card := Blogger{Handle: "nails.by_olena"}

	if !MergeBlogger(&card, rows[0]) {
		t.Fatal("the first run should change the card")
	}
	if MergeBlogger(&card, rows[0]) {
		t.Fatal("the second run of the same row should change nothing")
	}
}

func TestParseCountriesAndMerge(t *testing.T) {
	rows, bad, err := ParseCountries([]byte("Код,Старт роботи,Представник,Нотатки\nPL,01.09.2026,https://example.pl,\nPOLAND,,,\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(bad) != 1 {
		t.Fatalf("rows = %+v, bad = %+v", rows, bad)
	}
	if rows[0].Value.StartAt == nil || rows[0].Value.StartAt.Format("2006-01-02") != "2026-09-01" {
		t.Errorf("a day the sheet writes as 01.09.2026: %+v", rows[0].Value.StartAt)
	}

	card := Country{Code: "PL", Notes: "ринок дорогий"}
	if !MergeCountry(&card, rows[0]) {
		t.Fatal("a start date and a representative are a change")
	}
	if card.Notes != "ринок дорогий" {
		t.Error("an empty notes cell cleared the notes")
	}
	if MergeCountry(&card, rows[0]) {
		t.Error("the same row twice should change nothing")
	}
}

func TestParsePlans(t *testing.T) {
	rows, bad, _, err := ParsePlans([]byte("Місяць,Країна,Перегляди,Бюджет,Валюта\n09.2026,PL,500 000,12000,PLN\n2026-10,CZ,,,\n2026-13,PL,1,1,\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Month != "2026-09" || rows[0].Country != "PL" || rows[0].Row.Reach != 500000 || rows[0].Currency != "PLN" {
		t.Errorf("got %+v", rows[0])
	}
	if len(bad) != 1 || !strings.Contains(bad[0].Reason, "YYYY-MM") {
		t.Errorf("bad = %+v", bad)
	}
}

func TestNumberReadsTheSheetsSpellings(t *testing.T) {
	cases := map[string]float64{
		"12 000": 12000,
		"12 000": 12000,
		"350,50": 350.50,
		"4.5":    4.5,
		"12%":    12,
	}
	for in, want := range cases {
		got, ok := number(in)
		if !ok || got != want {
			t.Errorf("number(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "  ", "—", "n/a"} {
		if _, ok := number(in); ok {
			t.Errorf("number(%q) should read as 'not given'", in)
		}
	}
}

func TestNormMonth(t *testing.T) {
	cases := map[string]string{
		"2026-09":    "2026-09",
		"09.2026":    "2026-09",
		"9/2026":     "2026-09",
		"2026-09-01": "2026-09",
		"01.09.2026": "2026-09",
	}
	for in, want := range cases {
		if got := normMonth(in); got != want {
			t.Errorf("normMonth(%q) = %q, want %q", in, got, want)
		}
	}
}

// The transfer compares the delivery block by opening what is stored: a
// re-run must not re-seal the same address and report it as an update. The
// list deliberately drops the sealed value, so a card compared straight off a
// list would always look different — and, worse, saving that stripped copy
// would wipe the address.
func TestShippingDiffers(t *testing.T) {
	cipher, err := NewPersonalCipher("ZGV2LW9ubHkta2V5LWZvci1sb2NhbC13b3JrLTMyYiE=")
	if err != nil || cipher == nil {
		t.Fatalf("cipher: %v", err)
	}
	h := &Handler{cipher: cipher}
	ship := Shipping{Name: "Olena", City: "Kraków"}
	plain, err := encodeShipping(ship)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.Seal(plain, "BL1")
	if err != nil {
		t.Fatal(err)
	}
	card := Blogger{ID: "BL1", ShipEnc: sealed}

	if h.shippingDiffers(card, ship) {
		t.Error("the same address should read as unchanged")
	}
	if !h.shippingDiffers(card, Shipping{Name: "Olena", City: "Praha"}) {
		t.Error("a different city is a change")
	}
	if !h.shippingDiffers(Blogger{ID: "BL1"}, ship) {
		t.Error("a card with nothing stored differs from an address")
	}
	// A card whose sealed block was dropped (as a list does) must not be
	// mistaken for a card with no address.
	stripped := card
	stripped.ShipEnc = ""
	if !h.shippingDiffers(stripped, ship) {
		t.Error("a stripped card must be treated as unknown, not as empty")
	}
}

const adCSV = `Блогер,Місяць,Дата виходу,Тип роботи,Бюджет,Очікувані перегляди,Факт переглядів,Лайки,Коментарі,Оцінка контенту,Посилання
nails.by_olena,09.2026,01.09.2026,Оплата,3600,30000,30000,2700,300,4,https://instagram.com/p/1
mania.nails,,10.09.2026,Бартер,"2 500",20000,,,,,
unknown.one,09.2026,,Дивна,100,100,,,,,
`

func TestParseAds(t *testing.T) {
	rows, bad, err := ParseAds([]byte(adCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || len(bad) != 1 {
		t.Fatalf("rows = %d, bad = %+v", len(rows), bad)
	}

	first := rows[0]
	if first.Handle != "nails.by_olena" || first.Ad.Month != "2026-09" || first.Ad.Deal != DealPayment {
		t.Errorf("got %+v", first.Ad)
	}
	if first.Ad.Fee != 3600 || first.Ad.ExpectedViews != 30000 || first.Ad.Fact.Views != 30000 {
		t.Errorf("numbers: %+v", first.Ad)
	}
	// A date and no month: the month comes from the date, so the ad always
	// lands in a plan.
	if rows[1].Ad.Month != "2026-09" {
		t.Errorf("month = %q, want 2026-09", rows[1].Ad.Month)
	}
	// A published date means it came out, whatever the stage column says.
	if rows[0].Ad.Stage != StagePublished || rows[1].Ad.Stage != StagePublished {
		t.Errorf("stages = %q %q", rows[0].Ad.Stage, rows[1].Ad.Stage)
	}
	if bad[0].Reason == "" {
		t.Error("an unknown deal needs a reason")
	}
}

// The same row twice is the same ad: blogger, month and date identify it,
// because the MVP has no ids of ours.
func TestAdKeyAndRepeatability(t *testing.T) {
	rows, _, err := ParseAds([]byte(adCSV))
	if err != nil {
		t.Fatal(err)
	}
	ad := Ad{}

	if !MergeAd(&ad, rows[0]) {
		t.Fatal("the first run should fill the ad")
	}
	if MergeAd(&ad, rows[0]) {
		t.Fatal("the second run of the same row should change nothing")
	}
	if rows[0].Key() == rows[1].Key() {
		t.Error("two bloggers' ads are not the same ad")
	}
}

// A blank cell leaves what is already there: the export carries what the MVP
// knew, and OpsCore may already know more.
func TestMergeAdKeepsWhatTheSheetDoesNotSay(t *testing.T) {
	rows, _, err := ParseAds([]byte("Блогер,Місяць,Бюджет\nolena,09.2026,4000\n"))
	if err != nil {
		t.Fatal(err)
	}
	ad := Ad{Month: "2026-09", Fee: 1000, ExpectedViews: 50000, ContentScore: 5,
		Fact: Fact{Views: 12345}, Note: "домовленість"}

	if !MergeAd(&ad, rows[0]) {
		t.Fatal("a changed fee is a change")
	}
	if ad.Fee != 4000 {
		t.Errorf("fee = %v", ad.Fee)
	}
	if ad.ExpectedViews != 50000 || ad.ContentScore != 5 || ad.Fact.Views != 12345 || ad.Note != "домовленість" {
		t.Errorf("blank cells cleared data: %+v", ad)
	}
}

const adPackageCSV = `Блогер,ID інтеграції,Місяць,Дата плану,Бюджет,Продажі за промокодом,Прибуток за промокодом
olena,mvpA,2026-09,15.09.2026,1000,"12 500,50",4000
olena,mvpB,2026-09,15.09.2026,1000,,
olena,mvpC,2026-09,15.09.2026,1000,,
`

// runAds is planAds without the database: find, merge, remember.
func runAds(t *testing.T, x *adIndex, rows []AdTransfer) (created, changed int, ads []Ad) {
	t.Helper()
	for i, row := range rows {
		ad, found := x.find(row)
		if !found {
			ad = Ad{ID: "AD" + row.Ad.SourceID + strings.Repeat("x", i), BloggerID: "BL1"}
			created++
		}
		if MergeAd(&ad, row) {
			changed++
		}
		x.remember(row, ad)
		ads = append(ads, ad)
	}
	return created, changed, ads
}

func TestParseAdsReadsSourceIDAndPromo(t *testing.T) {
	rows, bad, err := ParseAds([]byte(adPackageCSV))
	if err != nil || len(bad) != 0 || len(rows) != 3 {
		t.Fatalf("rows = %d, bad = %+v, err = %v", len(rows), bad, err)
	}
	if rows[0].Ad.SourceID != "mvpA" || rows[0].Ad.PromoSales != 12500.5 || rows[0].Ad.PromoProfit != 4000 {
		t.Errorf("got %+v", rows[0].Ad)
	}
	if contains(rows[1].Fields, "promoSales") || contains(rows[1].Fields, "promoProfit") {
		t.Errorf("empty promo cells became fields: %v", rows[1].Fields)
	}
}

// A package of reels agreed for one day shares blogger, month and date; the
// MVP's id keeps them three ads, and a second run finds each again.
func TestAdIndexKeepsAPackageApart(t *testing.T) {
	rows, _, err := ParseAds([]byte(adPackageCSV))
	if err != nil {
		t.Fatal(err)
	}
	x := newAdIndex(nil, nil)
	created, _, ads := runAds(t, x, rows)
	if created != 3 {
		t.Fatalf("created = %d, want 3", created)
	}

	again := newAdIndex(ads, map[string]string{"BL1": "olena"})
	created, changed, _ := runAds(t, again, rows)
	if created != 0 || changed != 0 {
		t.Errorf("second run: created %d, changed %d; want nothing", created, changed)
	}
}

// An ad moved from a file without the id column is adopted by the first row
// that carries one, not duplicated; the rest of the package becomes new ads.
func TestAdIndexAdoptsAnAdWithoutID(t *testing.T) {
	rows, _, err := ParseAds([]byte(adPackageCSV))
	if err != nil {
		t.Fatal(err)
	}
	planned := rows[0].Ad.PlannedDate
	old := Ad{ID: "ADold", BloggerID: "BL1", Month: "2026-09", PlannedDate: planned, Stage: StagePlanned, Fee: 1000}
	x := newAdIndex([]Ad{old}, map[string]string{"BL1": "olena"})

	created, _, ads := runAds(t, x, rows)
	if created != 2 {
		t.Fatalf("created = %d, want 2 (one adopted)", created)
	}
	if ads[0].ID != "ADold" || ads[0].SourceID != "mvpA" {
		t.Errorf("first row should adopt the old ad: %+v", ads[0])
	}
	if ads[1].ID == "ADold" || ads[2].ID == "ADold" {
		t.Error("an adopted ad must not be adopted twice")
	}
}

// A file without the id column still matches by blogger, month and date.
func TestAdIndexWithoutIDUsesTheKey(t *testing.T) {
	rows, _, err := ParseAds([]byte(adCSV))
	if err != nil {
		t.Fatal(err)
	}
	x := newAdIndex(nil, nil)
	if created, _, _ := runAds(t, x, rows); created != 2 {
		t.Fatalf("created = %d, want 2", created)
	}
	if created, changed, _ := runAds(t, x, rows); created != 0 || changed != 0 {
		t.Errorf("second run: created %d, changed %d", created, changed)
	}
}

func TestParseCountriesFocus(t *testing.T) {
	rows, bad, err := ParseCountries([]byte("Код,Фокус\nPL,так\nDE,ні\nCZ,\n"))
	if err != nil || len(bad) != 0 || len(rows) != 3 {
		t.Fatalf("rows = %+v, bad = %+v, err = %v", rows, bad, err)
	}
	pl, de, cz := Country{}, Country{Focus: true}, Country{Focus: true}
	if !MergeCountry(&pl, rows[0]) || !pl.Focus {
		t.Errorf("PL: %+v", pl)
	}
	if !MergeCountry(&de, rows[1]) || de.Focus {
		t.Errorf("DE: %+v", de)
	}
	if MergeCountry(&cz, rows[2]) || !cz.Focus {
		t.Errorf("an empty focus cell must leave the flag: %+v", cz)
	}
}

// An empty likes cell leaves reactions unmeasured; a zero is a count.
func TestParseAdsMarksMeasuredReactions(t *testing.T) {
	rows, _, err := ParseAds([]byte("Блогер,Місяць,Факт переглядів,Лайки,Коментарі\n" +
		"a,09.2026,1000,,\nb,09.2026,1000,0,\nc,09.2026,1000,40,2\n"))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{false, true, true} {
		if got := rows[i].Ad.Fact.Reactions; got != want {
			t.Errorf("row %d: reactions = %v, want %v", i, got, want)
		}
	}
}

// A fact saved before the flag gets it on the next commit of the same file
// (the one-off "update"), and a file without likes never clears them.
func TestMergeAdReactions(t *testing.T) {
	rows, _, err := ParseAds([]byte("Блогер,Місяць,Факт переглядів,Лайки,Коментарі\n" +
		"a,09.2026,1000,40,2\nb,09.2026,2000,,\n"))
	if err != nil {
		t.Fatal(err)
	}
	old := Ad{Month: "2026-09", Fact: Fact{Views: 1000, Likes: 40, Comments: 2, Manual: true}}
	if !MergeAd(&old, rows[0]) || !old.Fact.Reactions {
		t.Errorf("flag not set: %+v", old.Fact)
	}
	if MergeAd(&old, rows[0]) {
		t.Error("the same row twice changed the ad")
	}

	counted := Ad{Month: "2026-09", Fact: Fact{Views: 1500, Likes: 30, Reactions: true}}
	if !MergeAd(&counted, rows[1]) {
		t.Fatal("new views are a change")
	}
	if counted.Fact.Views != 2000 || counted.Fact.Likes != 30 || !counted.Fact.Reactions {
		t.Errorf("blank likes cleared data: %+v", counted.Fact)
	}
}

// The headers of the pult's export (v226), one file per entity, as they reach
// the transfer screen.
var exportFiles = map[TransferEntity]string{
	TransferBloggers: "Instagram,Ім'я,Статус,Тип,Країна,Місто,Ніша,Контакт,Промокод,Підписники,Сер. перегляди,Перегляди TikTok,ER,Валюта," +
		"Ціна співпраці,Ціна співавторства,Ціна пост,Ціна сторіс,Прайс і умови,Досвід,Оцінка менеджера,Оцінка контенту,Довгострокова,Нотатки," +
		"Отримувач,Телефон,Країна доставки,Місто доставки,Індекс,Адреса,Email,Дані для відправки," +
		"Додано,Підписники на дату,Дані для відправки: дата\n" +
		"olena,Олена,active,blogger,PL,,,,OLENA10,12000,,,,PLN,,,,,,,,,,,,,,,,,,,,,\n",
	TransferCountries: "Код,Старт роботи,Партнерів повідомлено,Представник (посилання),Нотатки,Фокус\n" +
		"PL,2026-09-01,,https://instagram.com/rep.pl,,так\n",
	TransferPlans: "Місяць,Країна,Перегляди,Бюджет,Валюта\n2026-09,PL,500000,12000,PLN\n",
	TransferAds: "Блогер,ID інтеграції,Місяць,Дата виходу,Дата плану,Етап,Тип роботи,Бюджет,Очікувані перегляди,Факт переглядів,Лайки,Коментарі," +
		"Оцінка контенту,Продажі за промокодом,Прибуток за промокодом,Посилання,Нотатки,Етап (пульт),Гонорар,Товари,Коробка,Доставка," +
		"ER-знімок: дата,ER-знімок: перегляди,ER-знімок: лайки,ER-знімок: коментарі,Пакет,Чекаємо контент,Share,Додано\n" +
		"olena,mvpA,2026-09,2026-09-01,,published,payment,3600,30000,30000,,,,,,,,published,,,,,,,,,,,,\n",
}

func parseAs(e TransferEntity, data []byte) (int, error) {
	switch e {
	case TransferBloggers:
		rows, _, err := ParseBloggers(data)
		return len(rows), err
	case TransferCountries:
		rows, _, err := ParseCountries(data)
		return len(rows), err
	case TransferPlans:
		rows, _, _, err := ParsePlans(data)
		return len(rows), err
	default:
		rows, _, err := ParseAds(data)
		return len(rows), err
	}
}

// A file sent under another entity is refused and named, never planned into
// zeros (a countries file read as bloggers) or nonsense (bloggers read as
// countries).
func TestParseRefusesAnotherEntitysFile(t *testing.T) {
	entities := []TransferEntity{TransferBloggers, TransferCountries, TransferPlans, TransferAds}
	for _, file := range entities {
		for _, as := range entities {
			t.Run(string(file)+" as "+string(as), func(t *testing.T) {
				n, err := parseAs(as, []byte(exportFiles[file]))
				if file == as {
					if err != nil || n != 1 {
						t.Fatalf("own file: rows = %d, err = %v", n, err)
					}
					return
				}
				var wrong *WrongEntityError
				if !errors.As(err, &wrong) || !errors.Is(err, ErrTransferWrongEntity) {
					t.Fatalf("err = %v, want a wrong-entity refusal", err)
				}
				if wrong.LooksLike != file {
					t.Errorf("looks like %q, want %q", wrong.LooksLike, file)
				}
			})
		}
	}
}

// The export's move, window and page columns: «Перенесено з» is not taken
// for «Перенесено», an empty cell writes nothing, and the same file merged
// twice changes nothing the second time.
func TestParseAdsReadsMoveAndPages(t *testing.T) {
	csv := "Блогер,ID інтеграції,Місяць,Дата плану,План з,Перенесено з,Перенесено,Сторінка бренду,Відмічено\n" +
		"olena,gs-1,2026-12,2026-12-20,2026-12-05,2026-11,2026-11-28,brand.world,@brand\n" +
		"ivan,gs-2,2026-12,,,,,,\n"
	rows, bad, err := ParseAds([]byte(csv))
	if err != nil || len(bad) != 0 || len(rows) != 2 {
		t.Fatalf("rows %d, bad %+v, err %v", len(rows), bad, err)
	}
	a := rows[0].Ad
	if a.MovedFrom != "2026-11" || a.MovedAt == nil || a.MovedAt.Format(time.DateOnly) != "2026-11-28" ||
		a.PlanFrom == nil || a.PlanFrom.Format(time.DateOnly) != "2026-12-05" ||
		a.BrandPage != PageWorld || a.TagPage != "@brand" {
		t.Errorf("row 1 = %+v", a)
	}
	if b := rows[1].Ad; b.MovedFrom != "" || b.PlanFrom != nil || b.BrandPage != "" || b.TagPage != "" {
		t.Errorf("empty cells wrote something: %+v", b)
	}

	dst := Ad{Month: "2026-12", BrandPage: PageMain}
	if !MergeAd(&dst, rows[0]) {
		t.Fatal("first merge changed nothing")
	}
	if dst.MovedFrom != "2026-11" || dst.BrandPage != PageWorld || PageIssueOf(dst) == nil {
		t.Errorf("merged = %+v", dst)
	}
	if MergeAd(&dst, rows[0]) {
		t.Error("the same row merged twice changed something")
	}
	keep := Ad{Month: "2026-12", BrandPage: PageMain, TagPage: "x"}
	if MergeAd(&keep, rows[1]) && (keep.BrandPage != PageMain || keep.TagPage != "x") {
		t.Errorf("an empty cell cleared a value: %+v", keep)
	}
}

// The export's header as the pult writes it (opsExportData): the parts of
// «Бюджет» and the four days' snapshots after «Етап (пульт)».
const adPartsCSV = `Блогер,ID інтеграції,Місяць,Дата виходу,Етап,Бюджет,Факт переглядів,Лайки,Коментарі,Етап (пульт),Гонорар,Товари,Коробка,Доставка,День 1: дата,День 1: перегляди,День 1: лайки,День 1: коментарі,День 3: дата,День 3: перегляди,День 3: лайки,День 3: коментарі,День 7: дата,День 7: перегляди,День 7: лайки,День 7: коментарі,День 14: дата,День 14: перегляди,День 14: лайки,День 14: коментарі
olena,mvpA,2026-09,01.09.2026,evaluated,5000,30000,900,40,evaluated,3500,1000,200,300,2026-09-02,8000,,,2026-09-04,15000,500,20,,,,,2026-09-15,30000,900,40
olena,mvpB,2026-09,10.09.2026,published,4000,,,,published,4000,,,,2026-09-11,0,0,0,,,,,,,,,,,,
olena,mvpC,2026-09,12.09.2026,published,4000,,,,published,,1000,,,,,,,,,,,,,,,,,,
`

func TestParseAdsCostPartsAndSnaps(t *testing.T) {
	rows, bad, err := ParseAds([]byte(adPartsCSV))
	if err != nil || len(bad) != 0 || len(rows) != 3 {
		t.Fatalf("rows = %d, bad = %+v, err = %v", len(rows), bad, err)
	}
	tests := []struct {
		name                   string
		row                    AdTransfer
		fee, goods, box, deliv float64
		cost                   float64
		days                   []int
	}{
		{"every part", rows[0], 3500, 1000, 200, 300, 5000, []int{1, 3, 14}},
		{"fee only, as in v225", rows[1], 4000, 0, 0, 0, 4000, []int{1}},
		{"no fee part: the budget's remainder", rows[2], 3000, 1000, 0, 0, 4000, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := tt.row.Ad
			if a.Fee != tt.fee || a.GoodsCost != tt.goods || a.BoxCost != tt.box || a.DeliveryCost != tt.deliv {
				t.Errorf("parts = %v %v %v %v", a.Fee, a.GoodsCost, a.BoxCost, a.DeliveryCost)
			}
			if a.Cost() != tt.cost {
				t.Errorf("cost = %v, want the budget %v", a.Cost(), tt.cost)
			}
			var days []int
			for _, s := range a.Snaps {
				days = append(days, s.Day)
				if !s.Moved {
					t.Errorf("day %d not marked moved", s.Day)
				}
			}
			if !slices.Equal(days, tt.days) {
				t.Errorf("days = %v, want %v", days, tt.days)
			}
		})
	}

	d1 := rows[0].Ad.Snaps[0]
	if d1.Views != 8000 || !d1.HasViews || d1.Reactions || d1.At == nil || d1.At.Format(time.DateOnly) != "2026-09-02" {
		t.Errorf("day 1 = %+v", d1)
	}
	// «День 14» is not taken for «День 1», nor for the fact's views.
	if d14 := rows[0].Ad.Snaps[2]; d14.Views != 30000 || d14.Likes != 900 || d14.Comments != 40 || !d14.Reactions {
		t.Errorf("day 14 = %+v", d14)
	}
	if rows[0].Ad.Fact.Views != 30000 || rows[0].Ad.Fact.Likes != 900 {
		t.Errorf("fact = %+v", rows[0].Ad.Fact)
	}
	// A zero read on the day is a reading.
	if z := rows[1].Ad.Snaps[0]; !z.HasViews || !z.Reactions || z.Views != 0 {
		t.Errorf("zero day = %+v", z)
	}
}

func TestMergeAdCostPartsAndSnaps(t *testing.T) {
	rows, _, err := ParseAds([]byte(adPartsCSV))
	if err != nil {
		t.Fatal(err)
	}
	agent := DaySnap{Day: 7, Views: 20000, HasViews: true}
	ad := Ad{Month: "2026-09", Fee: 5000, BlockSize: 3, Snaps: []DaySnap{agent, {Day: 1, Views: 1, HasViews: true}}}
	if !MergeAd(&ad, rows[0]) {
		t.Fatal("parts and snaps are a change")
	}
	if ad.Fee != 3500 || ad.GoodsCost != 1000 || ad.BlockSize != 0 || ad.Cost() != 5000 {
		t.Errorf("cost = %+v", ad)
	}
	var days []int
	for _, s := range ad.Snaps {
		days = append(days, s.Day)
	}
	if !slices.Equal(days, []int{1, 3, 7, 14}) {
		t.Fatalf("days = %v", days)
	}
	if ad.Snaps[0].Views != 8000 || ad.Snaps[2] != agent {
		t.Errorf("the pult's day 1 replaces ours, a day it lacks stays: %+v", ad.Snaps)
	}
	if MergeAd(&ad, rows[0]) {
		t.Error("the same row again changes nothing")
	}

	// A file with the fee alone leaves the parcel's parts as they are.
	only, _, err := ParseAds([]byte("Блогер,Місяць,Дата виходу,Гонорар\nolena,2026-09,01.09.2026,3500\n"))
	if err != nil {
		t.Fatal(err)
	}
	if MergeAd(&ad, only[0]) || ad.GoodsCost != 1000 {
		t.Errorf("an empty part cleared a value: %+v", ad)
	}

	// A parcel 1C reported keeps 1C's cost and block.
	fed := Ad{Month: "2026-09", ShipmentID: "INF-000001", GoodsCost: 900, BoxCost: 50, BlockSize: 3}
	MergeAd(&fed, rows[0])
	if fed.GoodsCost != 900 || fed.BoxCost != 50 || fed.DeliveryCost != 0 || fed.BlockSize != 3 {
		t.Errorf("the export replaced 1C's parcel: %+v", fed)
	}
}

func TestLiveViews(t *testing.T) {
	tests := []struct {
		name string
		ad   Ad
		want float64
	}{
		{"no snapshots", Ad{}, 0},
		{"latest day with views", Ad{Snaps: []DaySnap{{Day: 1, Views: 10, HasViews: true}, {Day: 3, Views: 50, HasViews: true}, {Day: 7, Likes: 4, Reactions: true}}}, 50},
		{"the fact is in", Ad{Fact: Fact{Views: 900}, Snaps: []DaySnap{{Day: 3, Views: 50, HasViews: true}}}, 0},
	}
	for _, tt := range tests {
		if got := tt.ad.LiveViews(); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
