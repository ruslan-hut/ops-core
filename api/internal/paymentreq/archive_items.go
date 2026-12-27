package paymentreq

import (
	"slices"
	"strings"
	"time"
)

// States of a file being read.
const (
	AutoPending = "pending"
	AutoDone    = "done"
	AutoFailed  = "failed"
)

// Item is one line of the request's goods and services as it goes to 1C: the
// same goods from several documents are one line, their quantities and sums
// added (file_sha256 is the first document's file).
type Item struct {
	Name       string `json:"name"`
	Quantity   string `json:"quantity"`
	Amount     string `json:"amount"`
	Currency   string `json:"currency"`
	FileSHA256 string `json:"file_sha256,omitempty"`
}

// ItemRow is an item as the form shows it: every file it came from.
type ItemRow struct {
	Name     string   `json:"name"`
	Quantity string   `json:"quantity,omitempty"`
	Amount   string   `json:"amount"`
	Currency string   `json:"currency"`
	Files    []string `json:"files"`
	// Difference marks the line that makes the lines meet a document's total.
	Difference bool `json:"difference,omitempty"`
}

// CurrencyTotal is the sum of the items in one currency.
type CurrencyTotal struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}

// FileVerdict is what the summary concluded about one file.
type FileVerdict struct {
	// DuplicateOf is the file of the same receipt read before: this one does
	// not count.
	DuplicateOf string
	// Check is what a person should look at (DocCheck*), "" when nothing.
	Check string
	// Total is the document's total in kopecks, and whether it counts.
	Total int64
}

// ArchiveSummary is what the files of a request's archives add up to.
type ArchiveSummary struct {
	Items   []ItemRow
	Totals  []CurrencyTotal
	Verdict map[string]FileVerdict // by SHA-256
	// Sellers is how many different sellers the laid-out documents name.
	Sellers int
}

// receiptKeys are the ways one receipt photographed twice is told: its
// register's fiscal number and the receipt's number, else the seller, the
// moment and the total.
func receiptKeys(d ReceiptDoc, total int64, totalRead bool) []string {
	var keys []string
	if d.FiscalNumber != "" && d.Number != "" {
		keys = append(keys, "fn|"+d.FiscalNumber+"|"+strings.ToLower(d.Number))
	}
	if s := sellerKey(d); s != "" && d.DateTime != "" && totalRead {
		keys = append(keys, "st|"+s+"|"+d.DateTime+"|"+formatKop(total)+"|"+d.Currency)
	}
	return keys
}

// sellerKey tells sellers apart: by code, else by name without its legal form.
func sellerKey(d ReceiptDoc) string {
	if d.SellerCode != "" {
		return "c" + d.SellerCode
	}
	if k := nameKey(d.SellerName); k != "" {
		return "n" + k
	}
	return ""
}

// itemKey: the same goods are the same name, spaces and case aside, in the
// same currency. Similar names are not merged.
func itemKey(name, currency string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " ")) + "|" + currency
}

// maxPairDays is how far apart an invoice and the waybill of one purchase are
// dated at most.
const maxPairDays = 60

// readFile is a file the summary has been through; root is the one it repeats,
// itself when it counts.
type readFile struct {
	sha, root string
	doc       ReceiptDoc
	total     int64
	totalRead bool
}

// repeats reports whether two documents record one purchase though they share
// no receipt key: the same invoice (or waybill) attached twice, or a
// purchase's invoice and its waybill. Both take the same seller, currency and
// total; the pair also takes agreeing lines, since a monthly service costs
// the same every time.
func (f readFile) repeats(first readFile) bool {
	a, b := f.doc, first.doc
	if !tradeDoc(a.Type) || !tradeDoc(b.Type) || !f.totalRead || !first.totalRead ||
		f.total != first.total || f.total <= 0 || a.Currency != b.Currency || !sameSeller(a, b) {
		return false
	}
	days, dated := daysApart(a, b)
	if a.Type == b.Type {
		return a.Number != "" && strings.EqualFold(a.Number, b.Number) && (!dated || days == 0)
	}
	return (!dated || days <= maxPairDays) && linesAgree(a, b)
}

func tradeDoc(t string) bool { return t == DocTypeInvoice || t == DocTypeWaybill }

func tradePair(a, b string) bool { return tradeDoc(a) && tradeDoc(b) && a != b }

// sameSeller compares by code when both print one of the same kind (ЄДРПОУ or
// ІПН), else by name.
func sameSeller(a, b ReceiptDoc) bool {
	if a.SellerCode != "" && len(a.SellerCode) == len(b.SellerCode) {
		return a.SellerCode == b.SellerCode
	}
	k := nameKey(a.SellerName)
	return k != "" && k == nameKey(b.SellerName)
}

// daysApart is the days between two documents, false when one is not dated.
func daysApart(a, b ReceiptDoc) (int, bool) {
	if len(a.DateTime) < 10 || len(b.DateTime) < 10 {
		return 0, false
	}
	x, err1 := time.Parse(time.DateOnly, a.DateTime[:10])
	y, err2 := time.Parse(time.DateOnly, b.DateTime[:10])
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return int(x.Sub(y).Abs() / (24 * time.Hour)), true
}

// linesAgree holds when the lines may be of one purchase: the same sums, a
// name in common, or one document with no lines read.
func linesAgree(a, b ReceiptDoc) bool {
	sums := func(d ReceiptDoc) (kops []int64, names map[string]bool) {
		names = map[string]bool{}
		for _, l := range d.Lines {
			if kop, ok := parseKop(l.Amount); ok {
				kops = append(kops, kop)
				if l.Name != "" {
					names[itemKey(l.Name, "")] = true
				}
			}
		}
		slices.Sort(kops)
		return kops, names
	}
	ka, na := sums(a)
	kb, nb := sums(b)
	if len(ka) == 0 || len(kb) == 0 || slices.Equal(ka, kb) {
		return true
	}
	for n := range na {
		if nb[n] {
			return true
		}
	}
	return false
}

// Summarize adds up the read files in order: a document read before counts,
// its second photo and the waybill of an invoice counted do not; the same
// goods are one line. Payment instructions are passed over. Money in kopecks,
// by the code, never by the model.
func Summarize(fs []AutoFile) ArchiveSummary {
	s := ArchiveSummary{Verdict: map[string]FileVerdict{}}
	seen := map[string]string{}
	var read []readFile
	// paired are the counted invoices and waybills whose counterpart is found:
	// one takes one.
	paired := map[string]bool{}
	origin := map[string]string{}
	types := map[string]string{}
	rows := map[string]int{}
	qty := map[int]int64{}
	sums := map[int]int64{}
	totals := map[string]int64{}
	var currencies []string
	sellers := map[string]bool{}
	for _, f := range fs {
		if !f.counted() {
			continue
		}
		d := *f.Doc
		lines, total, check := docSums(d, f.Name)
		_, totalRead := parseKop(d.Total)
		v := FileVerdict{Check: check, Total: total}
		cur := readFile{sha: f.SHA256, root: f.SHA256, doc: d, total: total, totalRead: totalRead}
		keys := receiptKeys(d, total, totalRead)
		for _, k := range keys {
			if first, ok := seen[k]; ok {
				cur.root = first
				break
			}
		}
		for _, first := range read {
			if cur.root != cur.sha {
				break
			}
			if cur.repeats(first) && !(tradePair(d.Type, first.doc.Type) && paired[first.root]) {
				cur.root = first.root
			}
		}
		// A repeat's own keys lead to the first too: its next photo may share
		// only those.
		for _, k := range keys {
			if _, ok := seen[k]; !ok {
				seen[k] = cur.root
			}
		}
		read = append(read, cur)
		types[f.SHA256], origin[f.SHA256] = d.Type, f.Origin
		// Sellers are told among the laid-out files only: a repeat's is counted
		// with its first, unless that one is attached by hand.
		if k := sellerKey(d); k != "" && !f.manual() && (cur.root == cur.sha || origin[cur.root] == OriginManual) {
			sellers[k] = true
		}
		if cur.root != cur.sha {
			if tradePair(d.Type, types[cur.root]) {
				paired[cur.root] = true
			}
			v.DuplicateOf = cur.root
			s.Verdict[f.SHA256] = v
			continue
		}
		s.Verdict[f.SHA256] = v
		for _, l := range lines {
			diff := strings.HasPrefix(l.Name, "Розбіжність з підсумком ")
			key := itemKey(l.Name, l.Currency)
			if diff {
				key = "diff|" + f.SHA256 + "|" + key
			}
			i, ok := rows[key]
			if !ok {
				i = len(s.Items)
				rows[key] = i
				s.Items = append(s.Items, ItemRow{Name: l.Name, Currency: l.Currency, Difference: diff})
			}
			qty[i] += l.Milli
			sums[i] += l.Kop
			if r := &s.Items[i]; len(r.Files) == 0 || r.Files[len(r.Files)-1] != f.SHA256 {
				r.Files = append(r.Files, f.SHA256)
			}
			if _, ok := totals[l.Currency]; !ok {
				currencies = append(currencies, l.Currency)
			}
			totals[l.Currency] += l.Kop
		}
	}
	for i := range s.Items {
		s.Items[i].Amount = formatKop(sums[i])
		if qty[i] != 0 {
			s.Items[i].Quantity = formatMilli(qty[i])
		}
	}
	for _, c := range currencies {
		s.Totals = append(s.Totals, CurrencyTotal{Currency: c, Amount: formatKop(totals[c])})
	}
	s.Sellers = len(sellers)
	return s
}

// OneCItems is the list as 1C's table takes it.
func (s ArchiveSummary) OneCItems() []Item {
	out := make([]Item, 0, len(s.Items))
	for _, r := range s.Items {
		q := r.Quantity
		if q == "" {
			q = "0.000"
		}
		name := r.Name
		if rs := []rune(name); len(rs) > 150 {
			name = string(rs[:150])
		}
		it := Item{Name: name, Quantity: q, Amount: r.Amount, Currency: r.Currency}
		if len(r.Files) > 0 {
			it.FileSHA256 = r.Files[0]
		}
		out = append(out, it)
	}
	return out
}

// zipsToRemove are the archives every file of which was laid out and read as
// a document: the request keeps the files and no longer needs the archive.
// An archive refused whole, with an entry skipped (a repeat of a file the
// request has aside), or with a file not read as a document, stays.
func zipsToRemove(a Archive) []string {
	var out []string
	for _, z := range a.Zips {
		if z.State != ZipDone {
			continue
		}
		ok := z.Laid > 0
		for _, sk := range a.Skipped {
			if sk.ZipSHA256 == z.SHA256 && sk.Reason != SkipDuplicate {
				ok = false
			}
		}
		for _, f := range a.Files {
			if f.Zip == z.SHA256 && (f.State != AutoDone || f.Doc == nil || !f.Doc.IsDocument) {
				ok = false
			}
		}
		if ok {
			out = append(out, z.SHA256)
		}
	}
	return out
}
