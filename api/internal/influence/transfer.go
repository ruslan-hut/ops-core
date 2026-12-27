package influence

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Moving the MVP's data in. The «Інфлюенс-пульт» page keeps its records in
// its own database; the team exports them into a Google Sheet and OpsCore
// imports that sheet, repeatedly, for as long as the move lasts (Z4).
//
// Two rules decide everything here:
//
//   - An empty cell means "the sheet doesn't say", never "clear it". The
//     export is partial by nature — some fields exist only in OpsCore, some
//     only in the MVP — so a blank must not undo what was already moved or
//     typed by hand.
//   - An import is repeatable. The same file applied twice changes nothing
//     the second time, which is what makes "export again and re-run" a safe
//     way to catch up rather than a gamble.
//
// The original «БЛОГЕРЫ (Украина и мир)» spreadsheet is not touched at all —
// OpsCore never reads or writes it.

// TransferEntity is which directory a file carries.
type TransferEntity string

const (
	TransferBloggers  TransferEntity = "bloggers"
	TransferCountries TransferEntity = "countries"
	TransferPlans     TransferEntity = "plans"
	TransferAds       TransferEntity = "ads"
)

// KnownTransferEntity reports whether e is an entity the import understands.
func KnownTransferEntity(e TransferEntity) bool {
	_, ok := entityHeaders[e]
	return ok
}

// Errors the parser returns; the handler maps them onto codes.
var (
	ErrTransferEmpty       = errors.New("the file has no rows")
	ErrTransferUnreadable  = errors.New("the file is not readable as CSV or TSV")
	ErrTransferNoKeyColumn = errors.New("the file has no column to identify a row by")
	ErrTransferWrongEntity = errors.New("the file carries another entity")
)

// WrongEntityError is ErrTransferWrongEntity with what the file looks like.
type WrongEntityError struct {
	LooksLike TransferEntity
}

func (e *WrongEntityError) Error() string {
	return "the file looks like " + string(e.LooksLike)
}

// Is makes errors.Is(err, ErrTransferWrongEntity) hold.
func (e *WrongEntityError) Is(target error) bool { return target == ErrTransferWrongEntity }

// entityHeaders are the headers the pult's export writes for each entity,
// plus the Russian spellings a hand-kept sheet carries. The column matching
// is loose by design — «Представник» contains «ник», a bloggers file has a
// «Країна» — so a file of one entity parses under another into nothing, or
// into nonsense. Whole-cell matches tell the files apart.
var entityHeaders = map[TransferEntity][]string{
	TransferCountryPartners: partnerHeaders,
	TransferSettings:        {"налаштування", "ratesdate", "evaldays"},
	TransferExamples:        {"id прикладу", "автор", "коментар"},
	TransferBloggers: {"instagram", "ім'я", "імʼя", "имя", "статус", "тип", "країна", "страна", "місто", "город",
		"ніша", "ниша", "контакт", "промокод", "підписники", "подписчики", "сер. перегляди", "перегляди tiktok",
		"er", "валюта", "ціна співпраці", "ціна співавторства", "ціна пост", "ціна сторіс", "прайс і умови",
		"досвід", "опыт", "оцінка менеджера", "оцінка контенту", "довгострокова", "нотатки", "отримувач",
		"телефон", "країна доставки", "місто доставки", "індекс", "адреса", "email", "дані для відправки",
		"додано", "підписники на дату", "дані для відправки: дата", "claude: сер. перегляди", "claude: дата"},
	TransferCountries: {"код", "старт роботи", "партнерів повідомлено", "представник (посилання)", "представник",
		"нотатки", "фокус"},
	TransferPlans: {"місяць", "месяц", "країна", "страна", "перегляди", "бюджет", "валюта", "блогерів",
		"ціна перегляду (план)", "порядок", "наразі: блогерів", "наразі: перегляди", "наразі: формат",
		"наразі: витрати", "факт: блогерів", "факт: перегляди", "факт: витрачено"},
	TransferAds: {"блогер", "id інтеграції", "id интеграции", "місяць", "месяц", "дата виходу", "дата выхода",
		"дата плану", "етап", "этап", "тип роботи", "бюджет", "очікувані перегляди", "факт переглядів", "лайки",
		"коментарі", "оцінка контенту", "продажі за промокодом", "прибуток за промокодом", "посилання", "нотатки",
		"етап (пульт)", "гонорар", "er-знімок: дата", "er-знімок: перегляди", "er-знімок: лайки",
		"er-знімок: коментарі", "чекаємо контент", "share", "додано", "вид", "країна реклами"},
	TransferQuarters: {"місяці", "країна", "сума на період", "валюта", "ціль ціни перегляду",
		"перегляди на весь період", "нотатка", "змінено"},
	TransferCountryNotes: {"місяць", "країна", "коментар команди", "змінено"},
	ContentNew:           {"contentnew id"},
	ContentOrders:        {"contentorders id"},
	ContentTiktok:        {"contenttiktok id"},
}

// looksLike names the entity whose headers the file's header matches most.
// A tie names nothing: the file is then left to the key-column check.
func looksLike(header []string) (TransferEntity, map[TransferEntity]int) {
	score := map[TransferEntity]int{}
	for _, cell := range header {
		h := strings.ToLower(strings.TrimSpace(cell))
		if h == "" {
			continue
		}
		for e, known := range entityHeaders {
			if containsField(known, h) {
				score[e]++
			}
		}
	}
	var best TransferEntity
	bestN, tie := 0, false
	for e, n := range score {
		switch {
		case n > bestN:
			best, bestN, tie = e, n, false
		case n == bestN && n > 0:
			tie = true
		}
	}
	if tie {
		return "", score
	}
	return best, score
}

// checkEntity refuses a file whose header is plainly another entity's: one
// that matches more of another entity's columns than of the chosen one's.
func checkEntity(header []string, want TransferEntity) error {
	got, score := looksLike(header)
	if got != "" && got != want && score[got] > score[want] {
		return &WrongEntityError{LooksLike: got}
	}
	return nil
}

// TransferAction is what an import would do with one row.
type TransferAction string

const (
	ActionCreate    TransferAction = "create"
	ActionUpdate    TransferAction = "update"
	ActionUnchanged TransferAction = "unchanged"
	ActionSkip      TransferAction = "skip"
	// ActionDelete is a stored record the file leaves out where it is
	// authoritative — only a month of plans. It has no line in the file.
	ActionDelete TransferAction = "delete"
)

// TransferRow is one row of the file as the preview shows it.
type TransferRow struct {
	// Line is the row's line in the file, header counted, so an operator can
	// find it in the sheet.
	Line   int            `json:"line"`
	Key    string         `json:"key"`
	Action TransferAction `json:"action"`
	// Fields are the fields this row would write, by their OpsCore names —
	// what makes a preview worth reading.
	Fields []string `json:"fields,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

// TransferPlan is a whole file's worth of decisions.
type TransferPlan struct {
	Entity    TransferEntity `json:"entity"`
	Rows      []TransferRow  `json:"rows"`
	Create    int            `json:"create"`
	Update    int            `json:"update"`
	Unchanged int            `json:"unchanged"`
	Skipped   int            `json:"skipped"`
	Delete    int            `json:"delete,omitempty"`
	// DeletedFacts is how many of the deleted rows carried a fact typed by
	// hand, which goes with them.
	DeletedFacts int `json:"deletedFacts,omitempty"`
	// Applied is set by a commit; a preview leaves it zero.
	Applied int `json:"applied,omitempty"`

	// bloggers is the cards as a bloggers file would leave them, by handle.
	bloggers map[string]Blogger
}

// trim cuts the rows to n. Skipped rows stay ahead of the rest, deletions
// next: they are the ones that need a person.
func (p *TransferPlan) trim(n int) {
	if len(p.Rows) <= n {
		return
	}
	rank := func(a TransferAction) int {
		switch a {
		case ActionSkip:
			return 0
		case ActionDelete:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(p.Rows, func(a, b TransferRow) int { return rank(a.Action) - rank(b.Action) })
	p.Rows = p.Rows[:n]
}

func (p *TransferPlan) add(r TransferRow) {
	switch r.Action {
	case ActionCreate:
		p.Create++
	case ActionUpdate:
		p.Update++
	case ActionUnchanged:
		p.Unchanged++
	case ActionDelete:
		p.Delete++
	default:
		p.Skipped++
	}
	p.Rows = append(p.Rows, r)
}

// ---------- the file ----------

// transferGrid reads CSV or TSV into cells. The team exports from Google
// Sheets (comma) and pastes from it (tab), and a Windows Excel in between
// turns that into semicolons — so the separator is sniffed rather than
// demanded.
func transferGrid(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = sniffSeparator(data)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, ErrTransferUnreadable
	}
	if len(rows) < 2 {
		return nil, ErrTransferEmpty
	}
	return rows, nil
}

func sniffSeparator(data []byte) rune {
	line := string(data)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	counts := map[rune]int{',': 0, ';': 0, '\t': 0}
	inQuotes := false
	for _, ch := range line {
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes {
			if _, ok := counts[ch]; ok {
				counts[ch]++
			}
		}
	}
	best, bestN := ',', counts[',']
	for _, ch := range []rune{';', '\t'} {
		if counts[ch] > bestN {
			best, bestN = ch, counts[ch]
		}
	}
	return best
}

// column headers, matched loosely: the sheet is kept by hand and in two
// languages, so a header is recognised by what it contains.
type headerSpec struct {
	field   string
	aliases []string
}

// columns finds each spec's column in the header row; -1 when absent.
func columns(header []string, specs []headerSpec) map[string]int {
	out := make(map[string]int, len(specs))
	taken := map[int]bool{}
	for _, spec := range specs {
		out[spec.field] = -1
		for i, cell := range header {
			if taken[i] {
				continue
			}
			if matchesAny(strings.ToLower(strings.TrimSpace(cell)), spec.aliases) {
				out[spec.field], taken[i] = i, true
				break
			}
		}
	}
	return out
}

// ---------- bloggers ----------

var bloggerSpecs = []headerSpec{
	// The dates go first: «Підписники на дату» and «Дані для відправки: дата»
	// contain the words the followers and delivery columns are found by.
	{"createdAt", []string{"додано", "добавлен", "created"}},
	{"followersAt", []string{"підписники на дату", "подписчики на дату", "followers at"}},
	{"shipAt", []string{"дані для відправки: дата", "данные для отправки: дата", "shipping at"}},
	// Claude's reading, before the plain views and «ER» that its headers
	// contain; «залітних» before «з», which starts it.
	{"claudeAvg", []string{"claude: сер. перегляди"}},
	{"claudeN", []string{"claude: усього рілс"}},
	{"claudeUsed", []string{"claude: враховано"}},
	{"claudeCut", []string{"claude: залітних"}},
	{"claudeFrom", []string{"claude: з"}},
	{"claudeTo", []string{"claude: по"}},
	{"claudeAt", []string{"claude: дата"}},
	{"claudeNote", []string{"claude: примітка"}},
	{"handle", []string{"instagram", "нік", "ник", "handle", "акаунт"}},
	{"name", []string{"ім'я", "імʼя", "имя", "name"}},
	{"status", []string{"статус", "status"}},
	{"type", []string{"тип", "type"}},
	{"country", []string{"країна", "страна", "country"}},
	{"city", []string{"місто", "город", "city"}},
	{"niche", []string{"ніша", "ниша", "niche"}},
	{"contact", []string{"контакт", "contact"}},
	{"promoCode", []string{"промокод", "promo"}},
	{"followers", []string{"підписник", "подписчик", "followers"}},
	{"avgViews", []string{"сер. перегляди", "середні перегляди", "средние просмотры", "avg"}},
	{"tiktokViews", []string{"tiktok"}},
	{"er", []string{"er"}},
	{"currency", []string{"валюта", "currency"}},
	{"priceReels", []string{"ціна співпраці", "ціна reels", "цена", "price"}},
	{"priceCollab", []string{"співавторств", "соавторств", "collab"}},
	{"pricePost", []string{"пост", "post"}},
	{"priceStories", []string{"сторіс", "сторис", "stories"}},
	{"priceNote", []string{"прайс", "умови", "условия"}},
	{"quality", []string{"досвід", "опыт", "якість", "quality"}},
	{"rating", []string{"оцінка менеджера", "оценка менеджера", "rating"}},
	{"contentManual", []string{"оцінка контенту", "оценка контента", "content"}},
	{"longTerm", []string{"довгострок", "долгосрочн", "long"}},
	{"notes", []string{"нотатк", "заметк", "примітк", "notes"}},
	{"shipName", []string{"отримувач", "получатель", "recipient"}},
	{"shipPhone", []string{"телефон", "phone"}},
	{"shipCountry", []string{"країна доставки", "страна доставки"}},
	{"shipCity", []string{"місто доставки", "город доставки"}},
	{"shipZip", []string{"індекс", "индекс", "zip", "postcode"}},
	{"shipAddr", []string{"адреса", "адрес", "address"}},
	{"shipEmail", []string{"email", "пошта", "почта"}},
	{"shipRaw", []string{"повідомлення", "сообщение", "дані для відправки", "данные для отправки"}},
}

// human spellings the MVP's columns carry, mapped onto the stored codes.
var (
	statusWords  = map[string]string{"активний": BloggerStatusActive, "активный": BloggerStatusActive, "active": BloggerStatusActive, "перемовини": BloggerStatusTalks, "переговоры": BloggerStatusTalks, "talks": BloggerStatusTalks, "стоп": BloggerStatusStop, "stop": BloggerStatusStop}
	typeWords    = map[string]string{"блогер": BloggerTypeBlogger, "blogger": BloggerTypeBlogger, "викладач": BloggerTypeTeacher, "преподаватель": BloggerTypeTeacher, "teacher": BloggerTypeTeacher, "майстер": BloggerTypeMaster, "мастер": BloggerTypeMaster, "master": BloggerTypeMaster, "студія": BloggerTypeStudio, "студия": BloggerTypeStudio, "studio": BloggerTypeStudio}
	qualityWords = map[string]string{"топ": QualityTop, "топ контент": QualityTop, "top": QualityTop, "середнє": QualityAvg, "среднее": QualityAvg, "avg": QualityAvg, "не сподобалось": QualityBad, "не понравилось": QualityBad, "bad": QualityBad, "не працювали": QualityNone, "не работали": QualityNone, "none": QualityNone}
)

func codeOf(words map[string]string, raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "", true
	}
	code, ok := words[v]
	return code, ok
}

// BloggerTransfer is one parsed row plus what it would change.
type BloggerTransfer struct {
	Line     int
	Handle   string
	Blogger  Blogger
	Shipping Shipping
	// ShipAt is when the pult last changed the delivery block; nil writes
	// the transfer's own time, as before.
	ShipAt *time.Time
	// Fields names what the row actually carries, which is what the merge
	// writes and the preview lists.
	Fields []string
}

// ParseBloggers reads the file; a row with no handle is skipped with a reason
// rather than failing the import — a hand-kept sheet has blank lines.
func ParseBloggers(data []byte) ([]BloggerTransfer, []TransferRow, error) {
	grid, err := transferGrid(data)
	if err != nil {
		return nil, nil, err
	}
	if err := checkEntity(grid[0], TransferBloggers); err != nil {
		return nil, nil, err
	}
	cols := columns(grid[0], bloggerSpecs)
	if cols["handle"] < 0 {
		return nil, nil, ErrTransferNoKeyColumn
	}

	var out []BloggerTransfer
	var bad []TransferRow
	for i, row := range grid[1:] {
		line := i + 2
		get := func(field string) string { return cell(row, cols[field]) }

		handle := NormHandle(get("handle"))
		if handle == "" {
			continue // a blank line in the sheet, not a problem to report
		}
		if !ValidHandle(handle) {
			bad = append(bad, TransferRow{Line: line, Key: get("handle"), Action: ActionSkip,
				Reason: "the handle is not one Instagram could carry"})
			continue
		}
		t := BloggerTransfer{Line: line, Handle: handle, Blogger: Blogger{Handle: handle}}
		add := func(name string) { t.Fields = append(t.Fields, name) }

		if v := strings.TrimSpace(get("name")); v != "" {
			t.Blogger.Name = v
			add("name")
		}
		created, _, err := transferDate(get("createdAt"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "added date: " + err.Error()})
			continue
		}
		if created != nil {
			t.Blogger.CreatedAt = *created
			add("createdAt")
		}
		followersAt, _, err := transferDate(get("followersAt"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "followers date: " + err.Error()})
			continue
		}
		shipAt, _, err := transferDate(get("shipAt"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "delivery details date: " + err.Error()})
			continue
		}
		if v := get("status"); strings.TrimSpace(v) != "" {
			code, ok := codeOf(statusWords, v)
			if !ok {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown status " + strconv.Quote(strings.TrimSpace(v))})
				continue
			}
			t.Blogger.Status = code
			add("status")
		}
		if v := get("type"); strings.TrimSpace(v) != "" {
			code, ok := codeOf(typeWords, v)
			if !ok {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown blogger type " + strconv.Quote(strings.TrimSpace(v))})
				continue
			}
			t.Blogger.Type = code
			add("type")
		}
		if v := get("quality"); strings.TrimSpace(v) != "" {
			code, ok := codeOf(qualityWords, v)
			if !ok {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown experience " + strconv.Quote(strings.TrimSpace(v))})
				continue
			}
			t.Blogger.Quality = code
			add("quality")
		}
		if v := NormCountry(get("country")); v != "" {
			if !ValidCountry(v) {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "the country is not an ISO-2 code"})
				continue
			}
			t.Blogger.Country = v
			add("country")
		}
		if v := NormPromo(get("promoCode")); v != "" {
			if !ValidPromo(v) {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "the promo code has characters a shop cannot print"})
				continue
			}
			t.Blogger.PromoCode = v
			add("promoCode")
		}
		if v := strings.ToUpper(strings.TrimSpace(get("currency"))); v != "" {
			if !KnownCurrency(v) {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown currency " + strconv.Quote(v)})
				continue
			}
			t.Blogger.Currency = v
			add("currency")
		}
		for field, set := range map[string]func(string){
			"city":    func(v string) { t.Blogger.City = v },
			"niche":   func(v string) { t.Blogger.Niche = v },
			"contact": func(v string) { t.Blogger.Contact = v },

			"priceNote": func(v string) { t.Blogger.PriceNote = v },
			"notes":     func(v string) { t.Blogger.Notes = v },
		} {
			if v := strings.TrimSpace(get(field)); v != "" {
				set(v)
				add(field)
			}
		}
		for field, set := range map[string]func(float64){
			"avgViews":      func(v float64) { t.Blogger.AvgViews = v },
			"tiktokViews":   func(v float64) { t.Blogger.TikTokViews = v },
			"er":            func(v float64) { t.Blogger.ER = v },
			"priceReels":    func(v float64) { t.Blogger.PriceReels = v },
			"priceCollab":   func(v float64) { t.Blogger.PriceCollab = v },
			"pricePost":     func(v float64) { t.Blogger.PricePost = v },
			"priceStories":  func(v float64) { t.Blogger.PriceStories = v },
			"contentManual": func(v float64) { t.Blogger.ContentManual = v },
		} {
			if v, ok := number(get(field)); ok {
				set(v)
				add(field)
			}
		}
		if v, ok := number(get("claudeAvg")); ok && v > 0 {
			cv, err := claudeCells(v, get)
			if err != nil {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "Claude's views date: " + err.Error()})
				continue
			}
			t.Blogger.ClaudeViews = cv
			add("claudeViews")
		}
		if v, ok := number(get("followers")); ok {
			t.Blogger.Followers = int64(v)
			add("followers")
			// The date belongs to the count: without one it says nothing.
			if followersAt != nil {
				t.Blogger.FollowersAt = followersAt
				add("followersAt")
			}
		}
		if v, ok := number(get("rating")); ok && v >= 0 && v <= 5 {
			t.Blogger.Rating = int(v)
			add("rating")
		}
		if v := strings.TrimSpace(get("longTerm")); v != "" {
			t.Blogger.LongTerm = truthy(v)
			add("longTerm")
		}

		t.Shipping = Shipping{
			Country: strings.TrimSpace(get("shipCountry")),
			Name:    strings.TrimSpace(get("shipName")),
			Phone:   strings.TrimSpace(get("shipPhone")),
			City:    strings.TrimSpace(get("shipCity")),
			Zip:     strings.TrimSpace(get("shipZip")),
			Addr:    strings.TrimSpace(get("shipAddr")),
			Email:   strings.TrimSpace(get("shipEmail")),
			Raw:     strings.TrimSpace(get("shipRaw")),
		}
		if !t.Shipping.Empty() {
			add("shipping")
			t.ShipAt = shipAt
		}
		out = append(out, t)
	}
	return out, bad, nil
}

// claudeCells reads Claude's reading beside its average.
func claudeCells(avg float64, get func(string) string) (*ClaudeViews, error) {
	count := func(f string) int {
		v, _ := number(get(f))
		return int(max(v, 0))
	}
	cv := &ClaudeViews{Avg: avg, N: count("claudeN"), Used: count("claudeUsed"), Cut: count("claudeCut"),
		Note: strings.TrimSpace(get("claudeNote"))}
	for f, dst := range map[string]**time.Time{"claudeFrom": &cv.From, "claudeTo": &cv.To, "claudeAt": &cv.At} {
		day, _, err := transferDate(get(f))
		if err != nil {
			return nil, err
		}
		*dst = day
	}
	return cv, nil
}

// MergeBlogger writes a row onto a card, skipping every field the sheet left
// blank, and reports whether anything changed. This is the rule the whole
// transfer rests on: the sheet adds, it never clears.
func MergeBlogger(dst *Blogger, src BloggerTransfer) bool {
	changed := false
	set := func(name string, apply func()) {
		for _, f := range src.Fields {
			if f == name {
				apply()
				return
			}
		}
	}
	mark := func(before, after any) {
		if before != after {
			changed = true
		}
	}

	set("createdAt", func() {
		mark(dst.CreatedAt.Equal(src.Blogger.CreatedAt), true)
		dst.CreatedAt = src.Blogger.CreatedAt
	})
	set("followersAt", func() {
		mark(sameDay(dst.FollowersAt, src.Blogger.FollowersAt), true)
		dst.FollowersAt = src.Blogger.FollowersAt
	})
	set("name", func() { mark(dst.Name, src.Blogger.Name); dst.Name = src.Blogger.Name })
	set("status", func() { mark(dst.Status, src.Blogger.Status); dst.Status = src.Blogger.Status })
	set("type", func() { mark(dst.Type, src.Blogger.Type); dst.Type = src.Blogger.Type })
	set("country", func() { mark(dst.Country, src.Blogger.Country); dst.Country = src.Blogger.Country })
	set("city", func() { mark(dst.City, src.Blogger.City); dst.City = src.Blogger.City })
	set("niche", func() { mark(dst.Niche, src.Blogger.Niche); dst.Niche = src.Blogger.Niche })
	set("contact", func() { mark(dst.Contact, src.Blogger.Contact); dst.Contact = src.Blogger.Contact })
	set("promoCode", func() { mark(dst.PromoCode, src.Blogger.PromoCode); dst.PromoCode = src.Blogger.PromoCode })
	set("followers", func() { mark(dst.Followers, src.Blogger.Followers); dst.Followers = src.Blogger.Followers })
	set("avgViews", func() { mark(dst.AvgViews, src.Blogger.AvgViews); dst.AvgViews = src.Blogger.AvgViews })
	set("claudeViews", func() {
		cv := src.Blogger.ClaudeViews
		// Before v229 the export put Claude's average in the manager's empty
		// cell. A file that names both says whose it is, so the copy goes.
		if !containsField(src.Fields, "avgViews") && dst.AvgViews > 0 && math.Round(dst.AvgViews) == math.Round(cv.Avg) {
			dst.AvgViews, changed = 0, true
		}
		if !dst.ClaudeViews.same(cv) {
			dst.ClaudeViews, changed = cv, true
		}
	})
	set("tiktokViews", func() { mark(dst.TikTokViews, src.Blogger.TikTokViews); dst.TikTokViews = src.Blogger.TikTokViews })
	set("er", func() { mark(dst.ER, src.Blogger.ER); dst.ER = src.Blogger.ER })
	set("currency", func() { mark(dst.Currency, src.Blogger.Currency); dst.Currency = src.Blogger.Currency })
	set("priceReels", func() { mark(dst.PriceReels, src.Blogger.PriceReels); dst.PriceReels = src.Blogger.PriceReels })
	set("priceCollab", func() { mark(dst.PriceCollab, src.Blogger.PriceCollab); dst.PriceCollab = src.Blogger.PriceCollab })
	set("pricePost", func() { mark(dst.PricePost, src.Blogger.PricePost); dst.PricePost = src.Blogger.PricePost })
	set("priceStories", func() { mark(dst.PriceStories, src.Blogger.PriceStories); dst.PriceStories = src.Blogger.PriceStories })
	set("priceNote", func() { mark(dst.PriceNote, src.Blogger.PriceNote); dst.PriceNote = src.Blogger.PriceNote })
	set("quality", func() { mark(dst.Quality, src.Blogger.Quality); dst.Quality = src.Blogger.Quality })
	set("rating", func() { mark(dst.Rating, src.Blogger.Rating); dst.Rating = src.Blogger.Rating })
	set("contentManual", func() {
		mark(dst.ContentManual, src.Blogger.ContentManual)
		dst.ContentManual = src.Blogger.ContentManual
	})
	set("longTerm", func() { mark(dst.LongTerm, src.Blogger.LongTerm); dst.LongTerm = src.Blogger.LongTerm })
	set("notes", func() { mark(dst.Notes, src.Blogger.Notes); dst.Notes = src.Blogger.Notes })
	return changed
}

// ---------- countries ----------

var countrySpecs = []headerSpec{
	{"code", []string{"код", "країна", "страна", "code", "country"}},
	{"startAt", []string{"старт", "початок", "начало", "start"}},
	{"partnersNotifiedAt", []string{"партнер"}},
	{"partnerUrl", []string{"представник", "представитель", "url", "посилання"}},
	{"notes", []string{"нотатк", "заметк", "notes"}},
	{"focus", []string{"фокус", "focus", "в роботі", "в работе"}},
}

// CountryTransfer is one parsed country row.
type CountryTransfer struct {
	Line   int
	Code   string
	Fields []string
	Value  Country
}

// ParseCountries reads the countries file.
func ParseCountries(data []byte) ([]CountryTransfer, []TransferRow, error) {
	grid, err := transferGrid(data)
	if err != nil {
		return nil, nil, err
	}
	if err := checkEntity(grid[0], TransferCountries); err != nil {
		return nil, nil, err
	}
	cols := columns(grid[0], countrySpecs)
	if cols["code"] < 0 {
		return nil, nil, ErrTransferNoKeyColumn
	}

	var out []CountryTransfer
	var bad []TransferRow
	for i, row := range grid[1:] {
		line := i + 2
		get := func(f string) string { return cell(row, cols[f]) }

		code := NormCountry(get("code"))
		if code == "" {
			continue
		}
		if !ValidCountry(code) {
			bad = append(bad, TransferRow{Line: line, Key: get("code"), Action: ActionSkip,
				Reason: "not an ISO-2 country code"})
			continue
		}
		t := CountryTransfer{Line: line, Code: code, Value: Country{Code: code}}
		if v, ok, err := transferDate(get("startAt")); err != nil {
			bad = append(bad, TransferRow{Line: line, Key: code, Action: ActionSkip, Reason: "start date: " + err.Error()})
			continue
		} else if ok {
			t.Value.StartAt, t.Fields = v, append(t.Fields, "startAt")
		}
		if v, ok, err := transferDate(get("partnersNotifiedAt")); err != nil {
			bad = append(bad, TransferRow{Line: line, Key: code, Action: ActionSkip, Reason: "partners date: " + err.Error()})
			continue
		} else if ok {
			t.Value.PartnersNotifiedAt, t.Fields = v, append(t.Fields, "partnersNotifiedAt")
		}
		if v := strings.TrimSpace(get("partnerUrl")); v != "" {
			t.Value.PartnerURL, t.Fields = v, append(t.Fields, "partnerUrl")
		}
		if v := strings.TrimSpace(get("notes")); v != "" {
			t.Value.Notes, t.Fields = v, append(t.Fields, "notes")
		}
		if v := strings.TrimSpace(get("focus")); v != "" {
			t.Value.Focus, t.Fields = truthy(v), append(t.Fields, "focus")
		}
		out = append(out, t)
	}
	return out, bad, nil
}

// MergeCountry applies a row onto a card, blanks skipped.
func MergeCountry(dst *Country, src CountryTransfer) bool {
	changed := false
	has := func(name string) bool {
		for _, f := range src.Fields {
			if f == name {
				return true
			}
		}
		return false
	}
	if has("startAt") && !sameDay(dst.StartAt, src.Value.StartAt) {
		dst.StartAt, changed = src.Value.StartAt, true
	}
	if has("partnersNotifiedAt") && !sameDay(dst.PartnersNotifiedAt, src.Value.PartnersNotifiedAt) {
		dst.PartnersNotifiedAt, changed = src.Value.PartnersNotifiedAt, true
	}
	if has("partnerUrl") && dst.PartnerURL != src.Value.PartnerURL {
		dst.PartnerURL, changed = src.Value.PartnerURL, true
	}
	if has("notes") && dst.Notes != src.Value.Notes {
		dst.Notes, changed = src.Value.Notes, true
	}
	if has("focus") && dst.Focus != src.Value.Focus {
		dst.Focus, changed = src.Value.Focus, true
	}
	return changed
}

// ---------- plans ----------

var planSpecs = []headerSpec{
	// The pult's own columns go first: «Наразі: перегляди», «Факт: перегляди»
	// and «Ціна перегляду (план)» all contain «перегляд», and «Наразі:
	// блогерів» contains «блогер» — matched before the plain ones, they are
	// not taken for the goal's views or bloggers in any column order.
	{"sCount", []string{"наразі: блогер", "сейчас: блогер"}},
	{"sReach", []string{"наразі: перегляд", "сейчас: просмотр"}},
	{"sFmt", []string{"наразі: формат", "сейчас: формат"}},
	{"sBudget", []string{"наразі: витрат", "сейчас: расход"}},
	{"fCount", []string{"факт: блогер"}},
	{"fReach", []string{"факт: перегляд", "факт: просмотр"}},
	{"fBudget", []string{"факт: витрач", "факт: потрач"}},
	{"cpv", []string{"ціна перегляду", "цена просмотра", "cpv"}},
	{"order", []string{"порядок", "order"}},
	{"count", []string{"блогер", "count"}},
	{"month", []string{"місяць", "месяц", "month", "період", "период"}},
	{"country", []string{"країна", "страна", "country", "код"}},
	{"reach", []string{"перегляд", "просмотр", "reach", "охоплення"}},
	{"budget", []string{"бюджет", "budget"}},
	{"currency", []string{"валюта", "currency"}},
}

// planNumbers are the plan row's numeric columns, in the order a preview
// lists them.
var planNumbers = []string{"reach", "budget", "count", "cpv", "sCount", "sReach", "sBudget", "fCount", "fReach", "fBudget"}

// PlanTransfer is one row: a country's goal inside a month.
type PlanTransfer struct {
	Line     int
	Month    string
	Country  string
	Currency string
	Row      PlanRow
	// Order is the country's place in the month's table, from 1; 0 when
	// the file does not say.
	Order  int
	Fields []string
}

// PlanMonths is the countries a plans file names, by month — every row with
// a readable month counts, a skipped or an empty one included. A month whose
// row has an unreadable country holds "": what that row meant is unknown.
type PlanMonths map[string]map[string]bool

// ParsePlans reads the plans file: one row per month and country.
func ParsePlans(data []byte) ([]PlanTransfer, []TransferRow, PlanMonths, error) {
	grid, err := transferGrid(data)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := checkEntity(grid[0], TransferPlans); err != nil {
		return nil, nil, nil, err
	}
	cols := columns(grid[0], planSpecs)
	if cols["month"] < 0 || cols["country"] < 0 {
		return nil, nil, nil, ErrTransferNoKeyColumn
	}

	var out []PlanTransfer
	var bad []TransferRow
	named := PlanMonths{}
	for i, row := range grid[1:] {
		line := i + 2
		get := func(f string) string { return cell(row, cols[f]) }

		month := normMonth(get("month"))
		country := NormCountry(get("country"))
		if month == "" && country == "" {
			continue
		}
		key := month + " " + country
		if !ValidMonth(month) {
			bad = append(bad, TransferRow{Line: line, Key: key, Action: ActionSkip, Reason: "the month is not YYYY-MM"})
			continue
		}
		if named[month] == nil {
			named[month] = map[string]bool{}
		}
		if ValidCountry(country) {
			named[month][country] = true
		} else {
			named[month][""] = true
		}
		if !ValidCountry(country) {
			bad = append(bad, TransferRow{Line: line, Key: key, Action: ActionSkip, Reason: "not an ISO-2 country code"})
			continue
		}
		t := PlanTransfer{Line: line, Month: month, Country: country}
		for _, f := range planNumbers {
			if v, ok := number(get(f)); ok && v >= 0 {
				setPlanNumber(&t.Row, f, v)
				t.Fields = append(t.Fields, f)
			}
		}
		if v := strings.ToLower(strings.TrimSpace(get("sFmt"))); v != "" {
			if !slices.Contains(PlanFormats, v) {
				bad = append(bad, TransferRow{Line: line, Key: key, Action: ActionSkip, Reason: "unknown format " + strconv.Quote(v)})
				continue
			}
			t.Row.SFmt, t.Fields = v, append(t.Fields, "sFmt")
		}
		if raw := strings.TrimSpace(get("order")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				bad = append(bad, TransferRow{Line: line, Key: key, Action: ActionSkip, Reason: "the order is not a number from 1"})
				continue
			}
			t.Order, t.Fields = n, append(t.Fields, "order")
		}
		if v := strings.ToUpper(strings.TrimSpace(get("currency"))); v != "" {
			if !KnownCurrency(v) {
				bad = append(bad, TransferRow{Line: line, Key: key, Action: ActionSkip, Reason: "unknown currency " + strconv.Quote(v)})
				continue
			}
			t.Currency = v
		}
		if len(t.Fields) == 0 && t.Currency == "" {
			continue // a month and a country with no numbers say nothing
		}
		out = append(out, t)
	}
	return out, bad, named, nil
}

// PlanDrops is the countries a month loses to a file that names the month:
// the stored rows the file does not name for it, sorted. The file is the
// month's whole table, as the pult's × leaves it. A month the file has an
// unreadable country in loses nothing — that row may be any of them.
func PlanDrops(stored map[string]PlanRow, named map[string]bool) []string {
	if len(named) == 0 || named[""] {
		return nil
	}
	var out []string
	for c := range stored {
		if !named[c] {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

// HasFact reports whether a plan row carries a fact typed by hand.
func (r PlanRow) HasFact() bool {
	return r.FCount > 0 || r.FReach > 0 || r.FBudget > 0
}

// MergePlanRow applies a row's numbers onto a month's row, blanks skipped.
// The order is the month's, not the row's: MergePlanOrder.
func MergePlanRow(dst *PlanRow, src PlanTransfer) bool {
	changed := false
	for _, f := range src.Fields {
		switch f {
		case "order":
		case "sFmt":
			if dst.SFmt != src.Row.SFmt {
				dst.SFmt, changed = src.Row.SFmt, true
			}
		default:
			if v := planNumber(src.Row, f); planNumber(*dst, f) != v {
				setPlanNumber(dst, f, v)
				changed = true
			}
		}
	}
	return changed
}

// MergePlanOrder is a month's country order after a file's rows: the
// countries the file numbers, by their numbers, then the rest of the stored
// order as it was. A file that numbers nothing leaves the order alone.
func MergePlanOrder(stored []string, rows []PlanTransfer) []string {
	numbered := make([]PlanTransfer, 0, len(rows))
	for _, r := range rows {
		if r.Order > 0 {
			numbered = append(numbered, r)
		}
	}
	if len(numbered) == 0 {
		return stored
	}
	slices.SortStableFunc(numbered, func(a, b PlanTransfer) int { return a.Order - b.Order })
	out := make([]string, 0, len(numbered)+len(stored))
	seen := map[string]bool{}
	for _, r := range numbered {
		if !seen[r.Country] {
			seen[r.Country] = true
			out = append(out, r.Country)
		}
	}
	for _, c := range stored {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// planNumber reads one of the plan row's numeric fields by its JSON name.
func planNumber(r PlanRow, f string) float64 {
	switch f {
	case "reach":
		return r.Reach
	case "budget":
		return r.Budget
	case "cpv":
		return r.CPV
	case "count":
		return r.Count
	case "sCount":
		return r.SCount
	case "sReach":
		return r.SReach
	case "sBudget":
		return r.SBudget
	case "fCount":
		return r.FCount
	case "fReach":
		return r.FReach
	case "fBudget":
		return r.FBudget
	}
	return 0
}

// setPlanNumber writes one of the plan row's numeric fields by its JSON name.
func setPlanNumber(r *PlanRow, f string, v float64) {
	switch f {
	case "reach":
		r.Reach = v
	case "budget":
		r.Budget = v
	case "cpv":
		r.CPV = v
	case "count":
		r.Count = v
	case "sCount":
		r.SCount = v
	case "sReach":
		r.SReach = v
	case "sBudget":
		r.SBudget = v
	case "fCount":
		r.FCount = v
	case "fReach":
		r.FReach = v
	case "fBudget":
		r.FBudget = v
	}
}

// ---------- small readers ----------

// number reads a cell the sheet's way: a comma decimal mark, spaces or
// non-breaking spaces as thousands separators, a trailing % or currency sign.
// An unparseable or empty cell is "not given", never zero.
func number(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	s = strings.NewReplacer(" ", "", " ", "", " ", "", "%", "", ",", ".").Replace(s)
	s = strings.TrimRight(s, "€$₴złPLNUAHEURUSD ")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// transferDate reads a day in the formats the sheet carries. ok is false for
// an empty cell — which, as everywhere here, means "not given".
func transferDate(raw string) (*time.Time, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, false, nil
	}
	for _, layout := range []string{time.DateOnly, "02.01.2006", "02/01/2006", "2006/01/02", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return &t, true, nil
		}
	}
	return nil, false, errors.New("expected a date like 2026-09-01 or 01.09.2026")
}

// normMonth accepts YYYY-MM and the spellings a spreadsheet produces for it.
func normMonth(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, ".", "-")
	s = strings.ReplaceAll(s, "/", "-")
	parts := strings.Split(s, "-")
	switch len(parts) {
	case 2:
		if len(parts[0]) == 4 {
			return parts[0] + "-" + pad2(parts[1])
		}
		return parts[1] + "-" + pad2(parts[0]) // MM-YYYY
	case 3:
		if len(parts[0]) == 4 {
			return parts[0] + "-" + pad2(parts[1]) // a full date, month kept
		}
		return parts[2] + "-" + pad2(parts[1])
	}
	return s
}

func pad2(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

func sameDay(a, b *time.Time) bool {
	switch {
	case a == nil && b == nil:
		return true
	case a == nil || b == nil:
		return false
	}
	return a.Format(time.DateOnly) == b.Format(time.DateOnly)
}

// ---------- ads ----------

var adSpecs = []headerSpec{
	// The pult's own columns come first: their headers contain words the
	// older specs look for («етап», «перегляди», «лайки»), and a column is
	// taken by the first spec that matches it.
	{"pultStage", []string{"етап (пульт)", "этап (пульт)", "pult stage"}},
	// «Перенесено з» before «Перенесено»: the second header is a part of
	// the first.
	{"movedFrom", []string{"перенесено з", "перенесено с", "moved from"}},
	{"movedAt", []string{"перенесено", "moved at"}},
	{"planFrom", []string{"план з", "план с", "plan from"}},
	{"brandPage", []string{"сторінка бренду", "страница бренда", "brand page"}},
	{"tagPage", []string{"відмічено", "отмечено", "tagged"}},
	{"wait", []string{"чекаємо контент", "ждём контент", "ждем контент", "wait content"}},
	{"share", []string{"share"}},
	{"erAt", []string{"er-знімок: дата", "er-снимок: дата", "er snapshot: date"}},
	{"erViews", []string{"er-знімок: перегляди", "er-снимок: просмотры", "er snapshot: views"}},
	{"erLikes", []string{"er-знімок: лайки", "er-снимок: лайки", "er snapshot: likes"}},
	{"erComments", []string{"er-знімок: коментарі", "er-снимок: комментарии", "er snapshot: comments"}},
	{"createdAt", []string{"додано", "добавлен", "created"}},
	{"sourceId", []string{"id інтеграції", "id интеграции", "integration id", "source id"}},
	{"handle", []string{"instagram", "нік", "ник", "блогер", "handle"}},
	{"month", []string{"місяць", "месяц", "month", "період"}},
	{"published", []string{"дата виходу", "вийшла", "дата выхода", "published"}},
	{"planned", []string{"дата плану", "план дата", "planned"}},
	{"stage", []string{"етап", "этап", "stage", "статус"}},
	{"deal", []string{"тип роботи", "тип работы", "deal", "співпрац"}},
	// «Гонорар», «Товари», «Коробка», «Доставка» are «Бюджет» in parts, the
	// parcel's already divided between its ads; «Гонорар» goes before «fee»,
	// which a sheet with no «Бюджет» still finds it by.
	{"feePart", []string{"гонорар", "fee part"}},
	{"goods", []string{"товари", "товары", "goods"}},
	{"box", []string{"коробка", "box"}},
	{"delivery", []string{"доставка", "delivery"}},
	{"fee", []string{"бюджет", "вартість", "budget", "cost"}},
	{"expected", []string{"очікуван", "ожидаем", "expected"}},
	{"views", []string{"факт перегляд", "перегляди", "просмотры", "views"}},
	{"likes", []string{"лайк", "likes"}},
	{"comments", []string{"комент", "коммент", "comments"}},
	{"content", []string{"оцінка контенту", "оценка контента", "content"}},
	{"promoSales", []string{"продажі за промокод", "продажи по промокод", "promo sales"}},
	{"promoProfit", []string{"прибуток за промокод", "прибыль по промокод", "promo profit"}},
	{"url", []string{"посилання", "ссылка", "url", "link"}},
	{"note", []string{"нотатк", "заметк", "note"}},
	{"country", []string{"країна реклами", "страна рекламы", "ad country"}},
	{"kind", []string{"вид", "kind"}},
}

// snapSpecs are the export's «День N: дата / перегляди / лайки / коментарі»
// for the days named in the header. The colon keeps «День 1» off «День 14».
func snapSpecs(days []int) []headerSpec {
	var out []headerSpec
	for _, d := range days {
		n := strconv.Itoa(d)
		for _, part := range [][3]string{
			{"at", "дата", "date"}, {"views", "перегляди", "views"},
			{"likes", "лайки", "likes"}, {"comments", "коментарі", "comments"},
		} {
			out = append(out, headerSpec{snapField(d, part[0]), []string{
				"день " + n + ": " + part[1], "day " + n + ": " + part[2],
			}})
		}
	}
	return out
}

func snapField(day int, part string) string { return "d" + strconv.Itoa(day) + part }

// stageWords maps the MVP's spellings of a stage onto the stored codes.
var stageWords = map[string]string{
	"заплановано": StagePlanned, "запланировано": StagePlanned, "план": StagePlanned, "planned": StagePlanned,
	"опубліковано": StagePublished, "опубликовано": StagePublished, "вийшла": StagePublished, "published": StagePublished,
	"оцінено": StageEvaluated, "оценено": StageEvaluated, "evaluated": StageEvaluated,
	"скасовано": StageCanceled, "отменено": StageCanceled, "cancelled": StageCanceled, "canceled": StageCanceled,
	"домовились": StageAgreed, "договорились": StageAgreed, "agreed": StageAgreed,
	"тз надіслано": StageBrief, "тз отправлено": StageBrief, "brief": StageBrief,
	"відправлено": StageShipped, "отправлено": StageShipped, "shipped": StageShipped,
}

// pultStageWords maps «Етап (пульт)» — the pult's stage code as it is —
// onto ours: only «plan» is spelled differently.
var pultStageWords = map[string]string{
	"plan": StagePlanned, StageAgreed: StageAgreed, StageBrief: StageBrief, StageShipped: StageShipped,
	StagePublished: StagePublished, StageEvaluated: StageEvaluated, StageCanceled: StageCanceled,
}

// waitWords and shareWords read the pult's «Чекаємо контент» and «Share»:
// the export writes the codes, a hand-kept sheet the words.
var (
	waitWords  = map[string]string{WaitYes: WaitYes, "так": WaitYes, "да": WaitYes, WaitNo: WaitNo, "ні": WaitNo, "нет": WaitNo}
	shareWords = map[string]string{ShareNo: ShareNo, "ні": ShareNo, "нет": ShareNo, ShareYes: ShareYes, "так": ShareYes, "да": ShareYes, ShareNA: ShareNA, "🚫": ShareNA}
)

// dealWords maps the three kinds of deal the team uses (decision 25.10.2026).
var dealWords = map[string]string{
	"оплата": DealPayment, "payment": DealPayment,
	"бартер": DealBarter, "barter": DealBarter,
	"реферальна": DealReferral, "реферальная": DealReferral, "referral": DealReferral,
}

// AdTransfer is one parsed ad row. The blogger is named by handle: the MVP
// knows nothing of our ids.
type AdTransfer struct {
	Line   int
	Handle string
	Ad     Ad
	Fields []string
}

// AdKey is what made a row the same ad before the export carried the MVP's
// id: the blogger, the month and the date it came out (or was meant to).
// Without a date the link is the only thing left to tell two ads of one month
// apart. It still finds an ad imported from such a file, and serves a file
// that has no id column; a package of reels agreed for one day shares it,
// which is why the id comes first.
func AdKey(handle, month string, published, planned *time.Time, url string) string {
	switch {
	case published != nil:
		return handle + "|" + month + "|" + published.Format(time.DateOnly)
	case planned != nil:
		return handle + "|" + month + "|p" + planned.Format(time.DateOnly)
	default:
		return handle + "|" + month + "|" + strings.TrimSpace(url)
	}
}

// Key is this row's key by blogger, month and date (AdKey), and by kind when
// it is not an advert.
func (t AdTransfer) Key() string {
	return kindKey(AdKey(t.Handle, t.Ad.Month, t.Ad.PublishedAt, t.Ad.PlannedDate, t.Ad.PostURL), t.Ad.Kind)
}

// A transfer can come from an older schedule. Use the days named in the file.
var snapshotHeader = regexp.MustCompile(`(?i)(?:день|day) ([1-9][0-9]*):`)

// ParseAds reads the ads file.
func ParseAds(data []byte) ([]AdTransfer, []TransferRow, error) {
	grid, err := transferGrid(data)
	if err != nil {
		return nil, nil, err
	}
	if err := checkEntity(grid[0], TransferAds); err != nil {
		return nil, nil, err
	}
	var days []int
	for _, header := range grid[0] {
		if m := snapshotHeader.FindStringSubmatch(header); m != nil {
			if day, err := strconv.Atoi(m[1]); err == nil {
				days = append(days, day)
			}
		}
	}
	slices.Sort(days)
	days = slices.Compact(days)
	cols := columns(grid[0], append(snapSpecs(days), adSpecs...))
	if cols["handle"] < 0 {
		return nil, nil, ErrTransferNoKeyColumn
	}

	var out []AdTransfer
	var bad []TransferRow
	for i, row := range grid[1:] {
		line := i + 2
		get := func(f string) string { return cell(row, cols[f]) }

		handle := NormHandle(get("handle"))
		if handle == "" {
			continue
		}
		t := AdTransfer{Line: line, Handle: handle, Ad: Ad{Stage: StagePlanned}}
		add := func(f string) { t.Fields = append(t.Fields, f) }

		published, _, err := transferDate(get("published"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "published date: " + err.Error()})
			continue
		}
		planned, _, err := transferDate(get("planned"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "planned date: " + err.Error()})
			continue
		}
		month := normMonth(get("month"))
		if month == "" {
			if published != nil {
				month = published.Format("2006-01")
			} else if planned != nil {
				month = planned.Format("2006-01")
			}
		}
		if !ValidMonth(month) {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
				Reason: "no month, and no date to take one from"})
			continue
		}
		t.Ad.Month, t.Ad.PublishedAt, t.Ad.PlannedDate = month, published, planned
		if v := get("sourceId"); v != "" {
			t.Ad.SourceID = v
			add("sourceId")
		}
		// When the pult added it: the order of a month's bloggers without a
		// figure yet. Full time, not the day — a plan is filled in one sitting.
		created, _, err := transferDate(get("createdAt"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "added date: " + err.Error()})
			continue
		}
		if created != nil {
			t.Ad.CreatedAt = *created
			add("createdAt")
		}
		if published != nil {
			t.Ad.Stage = StagePublished
		}
		// «Етап (пульт)» carries the pult's own stage; «Етап» folds everything
		// before publication into planned and is read only without it.
		words, v := pultStageWords, get("pultStage")
		if strings.TrimSpace(v) == "" {
			words, v = stageWords, get("stage")
		}
		if strings.TrimSpace(v) != "" {
			code, ok := words[strings.ToLower(strings.TrimSpace(v))]
			if !ok {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown stage " + strconv.Quote(strings.TrimSpace(v))})
				continue
			}
			t.Ad.Stage = code
			add("stage")
		}
		if v := get("deal"); strings.TrimSpace(v) != "" {
			code, ok := dealWords[strings.ToLower(strings.TrimSpace(v))]
			if !ok {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown deal " + strconv.Quote(strings.TrimSpace(v))})
				continue
			}
			t.Ad.Deal = code
			add("deal")
		}
		kind, ok := parseKind(get("kind"))
		if !ok {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
				Reason: "unknown kind " + strconv.Quote(strings.TrimSpace(get("kind")))})
			continue
		}
		if kind != "" {
			t.Ad.Kind = kind
			add("kind")
		}
		if v := NormCountry(get("country")); v != "" {
			if !ValidCountry(v) {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "the country is not an ISO-2 code"})
				continue
			}
			t.Ad.Country = v
			add("country")
		}
		// The MVP's "budget" is the whole cost of one ad, parcel included.
		// Its parts, when the export has them, go each to its own field and
		// still add up to it; without them the budget is the fee, as before.
		if !parseCostParts(&t, get) {
			if v, ok := number(get("fee")); ok {
				t.Ad.Fee = v
				add("fee")
			}
		}
		snaps, err := parseSnaps(get, days)
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: err.Error()})
			continue
		}
		if len(snaps) > 0 {
			t.Ad.Snaps = snaps
			add("snaps")
		}
		if v, ok := number(get("expected")); ok {
			t.Ad.ExpectedViews = v
			add("expectedViews")
		}
		views, hasViews := number(get("views"))
		likes, hasLikes := number(get("likes"))
		comments, hasComments := number(get("comments"))
		// A likes or comments cell, even a zero, means somebody counted them
		// — the MVP's own test (likes != null). An empty one leaves them
		// unmeasured, and the ad gets no engagement rather than none.
		if hasViews {
			t.Ad.Fact.Views = views
			add("views")
		}
		if hasLikes || hasComments {
			t.Ad.Fact.Likes, t.Ad.Fact.Comments, t.Ad.Fact.Reactions = likes, comments, true
			add("reactions")
		}
		if hasViews || hasLikes || hasComments {
			t.Ad.Fact.Manual = true
		}
		erAt, _, err := transferDate(get("erAt"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "ER snapshot date: " + err.Error()})
			continue
		}
		erViews, hasERViews := number(get("erViews"))
		erLikes, hasERLikes := number(get("erLikes"))
		erComments, hasERComments := number(get("erComments"))
		if erAt != nil || hasERViews || hasERLikes || hasERComments {
			t.Ad.ERSnap = &ERSnap{At: erAt}
		}
		if erAt != nil {
			add("erSnapAt")
		}
		if hasERViews {
			t.Ad.ERSnap.Views = erViews
			add("erSnapViews")
		}
		// As with the fact: a reaction cell, even a zero, means they were
		// read; the pult leaves hidden likes empty and still counts comments.
		if hasERLikes || hasERComments {
			t.Ad.ERSnap.Likes, t.Ad.ERSnap.Comments, t.Ad.ERSnap.Reactions = erLikes, erComments, true
			add("erSnapReactions")
		}
		if v := strings.ToLower(strings.TrimSpace(get("wait"))); v != "" {
			code, ok := waitWords[v]
			if !ok {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown «wait content» " + strconv.Quote(v)})
				continue
			}
			t.Ad.WaitContent = code
			add("waitContent")
		}
		if v := strings.ToLower(strings.TrimSpace(get("share"))); v != "" {
			code, ok := shareWords[v]
			if !ok {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown share " + strconv.Quote(v)})
				continue
			}
			t.Ad.ShareContent = code
			add("shareContent")
		}
		if v, ok := number(get("content")); ok && v >= 0 && v <= 5 {
			t.Ad.ContentScore = v
			add("contentScore")
		}
		if v, ok := number(get("promoSales")); ok {
			t.Ad.PromoSales = v
			add("promoSales")
		}
		if v, ok := number(get("promoProfit")); ok {
			t.Ad.PromoProfit = v
			add("promoProfit")
		}
		if v := strings.TrimSpace(get("url")); v != "" {
			t.Ad.PostURL = v
			add("postUrl")
		}
		if v := strings.TrimSpace(get("note")); v != "" {
			t.Ad.Note = v
			add("note")
		}
		if v := normMonth(get("movedFrom")); v != "" && v != month {
			movedAt, _, err := transferDate(get("movedAt"))
			if err != nil {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "moved date: " + err.Error()})
				continue
			}
			t.Ad.MovedFrom, t.Ad.MovedAt = v, movedAt
			add("movedFrom")
		}
		planFrom, _, err := transferDate(get("planFrom"))
		if err != nil {
			bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip, Reason: "plan from: " + err.Error()})
			continue
		}
		if planFrom != nil {
			t.Ad.PlanFrom = planFrom
			add("planFrom")
		}
		if v := strings.TrimPrefix(strings.TrimSpace(get("brandPage")), "@"); v != "" {
			if !KnownBrandPage(v) {
				bad = append(bad, TransferRow{Line: line, Key: handle, Action: ActionSkip,
					Reason: "unknown brand page " + strconv.Quote(v)})
				continue
			}
			t.Ad.BrandPage = v
			add("brandPage")
		}
		if v := strings.TrimSpace(get("tagPage")); v != "" {
			t.Ad.TagPage = v
			add("tagPage")
		}
		out = append(out, t)
	}
	return out, bad, nil
}

// parseCostParts reads «Гонорар», «Товари», «Коробка», «Доставка». The
// parcel's parts are this ad's share already, so the block they were split
// in is not divided again. An empty part is not known, as everywhere here;
// with «Гонорар» empty the fee is what «Бюджет» leaves after the parts given.
// It reports whether any part was there.
func parseCostParts(t *AdTransfer, get func(string) string) bool {
	fee, hasFee := number(get("feePart"))
	found := hasFee
	for _, p := range []struct {
		field string
		dst   *float64
	}{{"goods", &t.Ad.GoodsCost}, {"box", &t.Ad.BoxCost}, {"delivery", &t.Ad.DeliveryCost}} {
		if v, ok := number(get(p.field)); ok {
			*p.dst, found = v, true
			t.Fields = append(t.Fields, p.field)
		}
	}
	if !found {
		return false
	}
	if !hasFee {
		budget, ok := number(get("fee"))
		if !ok {
			return true
		}
		fee = math.Round((budget-t.Ad.GoodsCost-t.Ad.BoxCost-t.Ad.DeliveryCost)*100) / 100
	}
	t.Ad.Fee = fee
	t.Fields = append(t.Fields, "fee")
	return true
}

// parseSnaps reads the days' snapshots; a day with every cell empty is not
// there. A zero is a reading like any other.
func parseSnaps(get func(string) string, days []int) ([]DaySnap, error) {
	var out []DaySnap
	for _, d := range days {
		at, _, err := transferDate(get(snapField(d, "at")))
		if err != nil {
			return nil, fmt.Errorf("day %d snapshot date: %w", d, err)
		}
		views, hasViews := number(get(snapField(d, "views")))
		likes, hasLikes := number(get(snapField(d, "likes")))
		comments, hasComments := number(get(snapField(d, "comments")))
		if at == nil && !hasViews && !hasLikes && !hasComments {
			continue
		}
		out = append(out, DaySnap{Day: d, At: at, Views: views, HasViews: hasViews,
			Likes: likes, Comments: comments, Reactions: hasLikes || hasComments, Moved: true})
	}
	return out, nil
}

// mergeSnaps lays the file's days over the stored ones: a day the file has
// is the pult's reading and replaces ours, a day it lacks stays.
func mergeSnaps(dst, src []DaySnap) ([]DaySnap, bool) {
	out := slices.Clone(dst)
	changed := false
	for _, s := range src {
		i := slices.IndexFunc(out, func(x DaySnap) bool { return x.Day == s.Day })
		switch {
		case i < 0:
			out = append(out, s)
			changed = true
		case !sameSnap(out[i], s):
			out[i] = s
			changed = true
		}
	}
	if !changed {
		return dst, false
	}
	slices.SortFunc(out, func(a, b DaySnap) int { return a.Day - b.Day })
	return out, true
}

func sameSnap(a, b DaySnap) bool {
	return sameDay(a.At, b.At) && a.Views == b.Views && a.HasViews == b.HasViews &&
		a.Likes == b.Likes && a.Comments == b.Comments && a.Reactions == b.Reactions && a.Moved == b.Moved
}

// MergeAd applies a row onto an ad, blanks skipped, and reports whether
// anything changed.
func MergeAd(dst *Ad, src AdTransfer) bool {
	changed := false
	has := func(f string) bool { return containsField(src.Fields, f) }

	if has("sourceId") && dst.SourceID != src.Ad.SourceID {
		dst.SourceID, changed = src.Ad.SourceID, true
	}
	if has("createdAt") && !dst.CreatedAt.Equal(src.Ad.CreatedAt) {
		dst.CreatedAt, changed = src.Ad.CreatedAt, true
	}
	if dst.Month != src.Ad.Month {
		dst.Month, changed = src.Ad.Month, true
	}
	if src.Ad.PublishedAt != nil && !sameDay(dst.PublishedAt, src.Ad.PublishedAt) {
		dst.PublishedAt, changed = src.Ad.PublishedAt, true
	}
	if src.Ad.PlannedDate != nil && !sameDay(dst.PlannedDate, src.Ad.PlannedDate) {
		dst.PlannedDate, changed = src.Ad.PlannedDate, true
	}
	if has("stage") && dst.Stage != src.Ad.Stage {
		dst.Stage, changed = src.Ad.Stage, true
	} else if dst.Stage == "" {
		dst.Stage, changed = src.Ad.Stage, true
	}
	if has("deal") && dst.Deal != src.Ad.Deal {
		dst.Deal, changed = src.Ad.Deal, true
	}
	if has("kind") && !sameKind(dst.Kind, src.Ad.Kind) {
		dst.Kind, changed = src.Ad.Kind, true
	}
	if has("country") && dst.Country != src.Ad.Country {
		dst.Country, changed = src.Ad.Country, true
	}
	if has("fee") && dst.Fee != src.Ad.Fee {
		dst.Fee, changed = src.Ad.Fee, true
		if dst.Price != 0 && (dst.Currency == "" || dst.Currency == "UAH") {
			dst.Price = src.Ad.Fee
		}
	}
	// A parcel 1C reported (ShipmentID) is 1C's: its cost and the block it
	// is split in are not the export's to replace (C11).
	if dst.ShipmentID == "" && (has("goods") || has("box") || has("delivery")) {
		goods, box, deliv := dst.GoodsCost, dst.BoxCost, dst.DeliveryCost
		if has("goods") {
			goods = src.Ad.GoodsCost
		}
		if has("box") {
			box = src.Ad.BoxCost
		}
		if has("delivery") {
			deliv = src.Ad.DeliveryCost
		}
		if goods != dst.GoodsCost || box != dst.BoxCost || deliv != dst.DeliveryCost || dst.BlockSize > 1 {
			dst.GoodsCost, dst.BoxCost, dst.DeliveryCost, dst.BlockSize = goods, box, deliv, 0
			changed = true
		}
	}
	if has("snaps") {
		if snaps, ok := mergeSnaps(dst.Snaps, src.Ad.Snaps); ok {
			dst.Snaps, changed = snaps, true
		}
	}
	if has("expectedViews") && dst.ExpectedViews != src.Ad.ExpectedViews {
		dst.ExpectedViews, changed = src.Ad.ExpectedViews, true
	}
	// Views and reactions merge separately, so a file with views and empty
	// likes keeps the likes counted before instead of wiping them.
	if has("views") || has("reactions") {
		fact := dst.Fact
		if has("views") {
			fact.Views = src.Ad.Fact.Views
		}
		if has("reactions") {
			fact.Likes, fact.Comments, fact.Reactions = src.Ad.Fact.Likes, src.Ad.Fact.Comments, true
		}
		if fact.Views != dst.Fact.Views || fact.Likes != dst.Fact.Likes ||
			fact.Comments != dst.Fact.Comments || fact.Reactions != dst.Fact.Reactions {
			fact.At, fact.Manual = src.Ad.Fact.At, true
			dst.Fact = fact
			changed = true
		}
	}
	if has("erSnapAt") || has("erSnapViews") || has("erSnapReactions") {
		snap := ERSnap{}
		if dst.ERSnap != nil {
			snap = *dst.ERSnap
		}
		if has("erSnapAt") {
			snap.At = src.Ad.ERSnap.At
		}
		if has("erSnapViews") {
			snap.Views = src.Ad.ERSnap.Views
		}
		if has("erSnapReactions") {
			snap.Likes, snap.Comments, snap.Reactions = src.Ad.ERSnap.Likes, src.Ad.ERSnap.Comments, true
		}
		if dst.ERSnap == nil || !sameDay(dst.ERSnap.At, snap.At) || snap.Views != dst.ERSnap.Views ||
			snap.Likes != dst.ERSnap.Likes || snap.Comments != dst.ERSnap.Comments || snap.Reactions != dst.ERSnap.Reactions {
			dst.ERSnap, changed = &snap, true
		}
	}
	if has("waitContent") && dst.WaitContent != src.Ad.WaitContent {
		dst.WaitContent, changed = src.Ad.WaitContent, true
	}
	if has("shareContent") && dst.ShareContent != src.Ad.ShareContent {
		dst.ShareContent, changed = src.Ad.ShareContent, true
	}
	if has("contentScore") && dst.ContentScore != src.Ad.ContentScore {
		dst.ContentScore, changed = src.Ad.ContentScore, true
	}
	if has("promoSales") && dst.PromoSales != src.Ad.PromoSales {
		dst.PromoSales, changed = src.Ad.PromoSales, true
	}
	if has("promoProfit") && dst.PromoProfit != src.Ad.PromoProfit {
		dst.PromoProfit, changed = src.Ad.PromoProfit, true
	}
	if has("postUrl") && dst.PostURL != src.Ad.PostURL {
		dst.PostURL, changed = src.Ad.PostURL, true
	}
	if has("note") && dst.Note != src.Ad.Note {
		dst.Note, changed = src.Ad.Note, true
	}
	if has("movedFrom") && (dst.MovedFrom != src.Ad.MovedFrom || !sameDay(dst.MovedAt, src.Ad.MovedAt)) {
		dst.MovedFrom, dst.MovedAt, changed = src.Ad.MovedFrom, src.Ad.MovedAt, true
	}
	if has("planFrom") && !sameDay(dst.PlanFrom, src.Ad.PlanFrom) {
		dst.PlanFrom, changed = src.Ad.PlanFrom, true
	}
	if has("brandPage") && dst.BrandPage != src.Ad.BrandPage {
		dst.BrandPage, changed = src.Ad.BrandPage, true
	}
	if has("tagPage") && dst.TagPage != src.Ad.TagPage {
		dst.TagPage, changed = src.Ad.TagPage, true
	}
	return changed
}

// adIndex finds the stored ad a row is about. A row with the MVP's id is
// found by it; failing that it adopts an ad with no id under the same AdKey —
// one imported from a file without the id column — so adding the column does
// not duplicate what was already moved. A row without an id is found by
// AdKey alone, as before.
type adIndex struct {
	bySource map[string]Ad
	byKey    map[string]Ad
}

func newAdIndex(existing []Ad, handleOf map[string]string) *adIndex {
	x := &adIndex{bySource: map[string]Ad{}, byKey: map[string]Ad{}}
	for _, a := range existing {
		if a.SourceID != "" {
			x.bySource[a.SourceID] = a
		}
		x.byKey[kindKey(AdKey(handleOf[a.BloggerID], a.Month, a.PublishedAt, a.PlannedDate, a.PostURL), a.Kind)] = a
	}
	return x
}

func (x *adIndex) find(row AdTransfer) (Ad, bool) {
	if row.Ad.SourceID != "" {
		if a, ok := x.bySource[row.Ad.SourceID]; ok {
			return a, true
		}
		if a, ok := x.byKey[row.Key()]; ok && a.SourceID == "" {
			return a, true
		}
		return Ad{}, false
	}
	a, ok := x.byKey[row.Key()]
	// A row that does not say its kind is the same integration even after a
	// person made it something else here.
	for i := 0; !ok && row.Ad.Kind == "" && i < len(Kinds); i++ {
		a, ok = x.byKey[kindKey(row.Key(), Kinds[i])]
	}
	return a, ok
}

// remember keeps the index current after a write, so a file that names the
// same ad twice behaves like two runs, and an ad adopted by one row of a
// package is not adopted again by the next.
func (x *adIndex) remember(row AdTransfer, ad Ad) {
	if ad.SourceID != "" {
		x.bySource[ad.SourceID] = ad
	}
	if cur, ok := x.byKey[row.Key()]; !ok || row.Ad.SourceID == "" || cur.ID == ad.ID {
		x.byKey[row.Key()] = ad
	}
}

func containsField(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
