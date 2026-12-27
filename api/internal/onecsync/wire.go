package onecsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/orgstructure"
	"github.com/ruslan-hut/ops-core/api/internal/paymentreq"
)

// The wire types mirror 1C's OData field names exactly, Cyrillic keys and
// all, so 1C can POST its native payload with no transformation on their
// side. Every mapping quirk lives in this file; nothing downstream sees a
// Ukrainian or Russian field name.

// ErrEmptyPayload fires when a well-formed request carries no rows. Almost
// always a misconfigured 1C job rather than a deliberate no-op, so it's
// worth surfacing rather than returning "0 changes, all good".
var ErrEmptyPayload = errors.New("payload contains no rows")

// oneCTimeLayouts covers what 1C actually emits. It sends local naive
// timestamps ("2026-07-13T00:00:00") rather than RFC3339 with a zone, and
// uses year 1 as its null date.
var oneCTimeLayouts = []string{
	"2006-01-02T15:04:05",
	time.RFC3339,
	"2006-01-02",
}

// nullYear is 1C's "no value" date ("0001-01-01T00:00:00").
const nullYear = 1

type wireUnit struct {
	RefKey      string `json:"Ref_Key"`
	ParentKey   string `json:"Parent_Key"`
	Description string `json:"Description"`
	// Руководитель is a *flag*, not a reference: department rows carry null,
	// and exactly one position row inside each department carries true to mark
	// it as that department's chief post. `null` decodes to false.
	IsChief bool `json:"Руководитель"`
	// Тимлид marks a team lead's post, apart from Руководитель on purpose: in
	// 1C the chief flag drives payment-request limits, and a team lead has none
	// of that. Any number of posts in a unit may carry it. `null` decodes to
	// false, and a 1C that doesn't send it yet leaves everyone without one.
	IsTeamLead bool `json:"Тимлид"`
}

type wireEmployee struct {
	RefKey      string `json:"Ref_Key"`
	Description string `json:"Description"`
	Email       string `json:"Емейл"`
	Surname     string `json:"Фамилия"`
	FirstName   string `json:"Имя"`
	Patronymic  string `json:"Отчество"`
	Phone       string `json:"Телефон"`
	BirthDate   string `json:"ДатаРождения"`
	Address     string `json:"Адрес"`
}

type wireAssignment struct {
	Employee string `json:"Сотрудник_Key"`
	Position string `json:"Должность_Key"`
	Actual   bool   `json:"Актуальность"`
	PartTime bool   `json:"Совместитель"`
	Period   string `json:"Period"`
}

// decodeRows accepts either a single object or an array of them, because
// 1C's OData responses are arrays while a change-triggered push is a single
// row, and requiring the caller to know which shape we want is a needless
// integration failure mode.
//
// Unknown fields are tolerated on purpose: 1C entities carry dozens of
// columns we don't model (ИНН, Паспорт, Инвалид…), and a new one appearing
// upstream must not start rejecting the whole payload. This is the one
// place in the codebase where we deliberately don't use
// httpx.ReadJSON/DisallowUnknownFields.
func decodeRows[T any](raw json.RawMessage) ([]T, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, ErrEmptyPayload
	}

	// An OData response may be wrapped as {"value": [...]}; unwrap so a
	// raw paste of 1C's output works too.
	if strings.HasPrefix(trimmed, "{") {
		var wrapper struct {
			Value json.RawMessage `json:"value"`
		}
		if err := json.Unmarshal(raw, &wrapper); err == nil && len(wrapper.Value) > 0 {
			return decodeRows[T](wrapper.Value)
		}
	}

	if strings.HasPrefix(trimmed, "[") {
		var rows []T
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, fmt.Errorf("decode array: %w", err)
		}
		if len(rows) == 0 {
			return nil, ErrEmptyPayload
		}
		return rows, nil
	}

	var one T
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, fmt.Errorf("decode object: %w", err)
	}
	return []T{one}, nil
}

// normRef maps 1C's zero-GUID onto "" and trims whitespace, so every
// downstream emptiness check is a plain `== ""`.
func normRef(s string) string {
	s = strings.TrimSpace(s)
	if s == orgstructure.ZeroGUID {
		return ""
	}
	return s
}

// parseOneCTime returns the zero time for absent, unparseable, and 1C's
// year-1 null date alike. A bad timestamp is not worth failing an import
// over — it degrades one sort key.
func parseOneCTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range oneCTimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() <= nullYear {
				return time.Time{}
			}
			return t.UTC()
		}
	}
	return time.Time{}
}

// toUnit converts a wire row. Kind is derived from the tree position:
// a row with no parent is a department, a row inside one is a position.
// It is display metadata only — no permission logic reads it — so a
// deeper-than-expected staffing schedule degrades the label, not the
// permission model.
func (w wireUnit) toUnit(now time.Time) (orgstructure.Unit, error) {
	id := normRef(w.RefKey)
	if id == "" {
		return orgstructure.Unit{}, errors.New("Ref_Key is required")
	}
	parent := normRef(w.ParentKey)
	kind := orgstructure.KindPosition
	if parent == "" {
		kind = orgstructure.KindDepartment
	}
	return orgstructure.Unit{
		ID:                 id,
		ParentID:           parent,
		Name:               strings.TrimSpace(w.Description),
		Kind:               kind,
		IsChiefPosition:    w.IsChief,
		IsTeamLeadPosition: w.IsTeamLead,
		Active:             true,
		SyncedAt:           now,
	}, nil
}

func (w wireAssignment) toAssignment(now time.Time) (orgstructure.Assignment, error) {
	emp := normRef(w.Employee)
	pos := normRef(w.Position)
	if emp == "" {
		return orgstructure.Assignment{}, errors.New("Сотрудник_Key is required")
	}
	if pos == "" {
		return orgstructure.Assignment{}, errors.New("Должность_Key is required")
	}
	return orgstructure.Assignment{
		ID:          orgstructure.AssignmentID(emp, pos),
		EmployeeRef: emp,
		PositionRef: pos,
		Actual:      w.Actual,
		PartTime:    w.PartTime,
		Period:      parseOneCTime(w.Period),
		SyncedAt:    now,
	}, nil
}

// wirePaymentRequest is one ЗаявкаНаОплату row. Unlike employees it is the
// document's whole state: an absent optional field means 1C cleared it.
type wirePaymentRequest struct {
	RefKey        string      `json:"Ref_Key"`
	Number        string      `json:"Номер"`
	Date          string      `json:"Дата"`
	Status        string      `json:"СтатусЗаявки"`
	StatusComment string      `json:"СтатусКомментарий"`
	Amount        json.Number `json:"Сумма"`
	Currency      string      `json:"Валюта"`
	Firm          string      `json:"Фирма"`
	Applicant     string      `json:"СотрудникЗаявитель_Key"`
	Unit          string      `json:"ПодразделениеЗаявителя_Key"`
	Approver      string      `json:"СотрудникРуководитель_Key"`
	Recipient     string      `json:"Получатель"`
	RecipientKind string      `json:"ПолучательТип"`
	// RecipientRef and RecipientCode name a counterparty recipient for the
	// duplicate check: its ref and КодПоЕДРПОУ (or ИНН of a person). Optional.
	RecipientRef  string `json:"Получатель_Key"`
	RecipientCode string `json:"ПолучательКод"`
	OperationKind string `json:"ВидОперации"`
	PayMethod     string `json:"СпособОплаты"`
	Purpose       string `json:"НазначениеПлатежа"`
	Account       string `json:"РасчетныйСчет"`
	BankName      string `json:"НаименованиеБанка"`
	CardNumber    string `json:"НомерКарты"`
	// PaymentURL is РеквизитыОплатыСылкаНаОплату of a link-paid request. Optional.
	PaymentURL string `json:"СсылкаНаОплату"`
	ChangedAt  string `json:"ДатаИзменения"`
	// The cash desk the request pays from and its account: Касса,
	// Касса.РасчетныйСчет.Номер (else Касса.IBAN). Optional.
	CashRef  string `json:"Касса_Key"`
	Cash     string `json:"Касса"`
	CashIBAN string `json:"КассаIBAN"`

	// The influence module's additions (Z11, C10, P12): the document the
	// request stands on, the ads it pays for, and 1C's own answer to "was it
	// actually paid" — a posted cash order, not a status, because «Оплачено
	// по контракту» is not among СтатусЗаявки.
	Basis   *wireBasis  `json:"Основание"`
	AdIDs   []string    `json:"IDРекламы"`
	Paid    bool        `json:"Оплачено"`
	PaidAt  string      `json:"ДатаОплаты"`
	PaidUAH json.Number `json:"СуммаUAH"`
}

// wireBasis is ЗаявкаНаОплату.ДокументОснование with its own sum.
type wireBasis struct {
	Kind     string      `json:"Вид"`
	RefKey   string      `json:"Документ_Key"`
	Number   string      `json:"Номер"`
	Date     string      `json:"Дата"`
	Amount   json.Number `json:"Сумма"`
	Currency string      `json:"Валюта"`
}

// toPaymentRequest validates and converts a row. Errors end up in the sync log,
// so they name the field and never quote a value.
func (w wirePaymentRequest) toPaymentRequest(now time.Time) (paymentreq.Request, error) {
	ref := normRef(w.RefKey)
	if ref == "" {
		return paymentreq.Request{}, errors.New("Ref_Key is required")
	}
	number := strings.TrimSpace(w.Number)
	if number == "" {
		return paymentreq.Request{}, errors.New("Номер is required")
	}
	date := parseOneCTime(w.Date)
	if date.IsZero() {
		return paymentreq.Request{}, errors.New("Дата is required")
	}
	status := strings.TrimSpace(w.Status)
	if status == "" {
		return paymentreq.Request{}, errors.New("СтатусЗаявки is required")
	}
	applicant := normRef(w.Applicant)
	if applicant == "" {
		return paymentreq.Request{}, errors.New("СотрудникЗаявитель_Key is required")
	}
	unit := normRef(w.Unit)
	if unit == "" {
		return paymentreq.Request{}, errors.New("ПодразделениеЗаявителя_Key is required")
	}
	amount := strings.TrimSpace(w.Amount.String())
	if amount != "" {
		if _, ok := new(big.Rat).SetString(amount); !ok {
			return paymentreq.Request{}, errors.New("Сумма is not a number")
		}
	}
	kind := strings.TrimSpace(w.RecipientKind)
	return paymentreq.Request{
		Ref:           ref,
		Number:        number,
		Date:          date,
		Status:        status,
		StatusComment: strings.TrimSpace(w.StatusComment),
		Amount:        amount,
		Currency:      strings.TrimSpace(w.Currency),
		Firm:          strings.TrimSpace(w.Firm),
		ApplicantRef:  applicant,
		UnitRef:       unit,
		ApproverRef:   normRef(w.Approver),
		Recipient:     paymentreq.RecipientText(kind, w.Recipient),
		RecipientKind: kind,
		RecipientRef:  normRef(w.RecipientRef),
		RecipientCode: strings.Join(strings.Fields(w.RecipientCode), ""),
		OperationKind: strings.TrimSpace(w.OperationKind),
		PayMethod:     strings.TrimSpace(w.PayMethod),
		Purpose:       strings.TrimSpace(w.Purpose),
		Account:       strings.TrimSpace(w.Account),
		BankName:      strings.TrimSpace(w.BankName),
		CardNumber:    strings.TrimSpace(w.CardNumber),
		PaymentURL:    strings.TrimSpace(w.PaymentURL),
		CashRef:       normRef(w.CashRef),
		Cash:          strings.TrimSpace(w.Cash),
		CashIBAN:      strings.ToUpper(strings.Join(strings.Fields(w.CashIBAN), "")),
		ChangedAt:     parseOneCTime(w.ChangedAt),
		SyncedAt:      now,
		Basis:         w.Basis.toBasis(),
		AdIDs:         cleanIDs(w.AdIDs),
		Paid:          w.Paid,
		PaidAt:        optionalTime(parseOneCTime(w.PaidAt)),
		PaidUAH:       strings.TrimSpace(w.PaidUAH.String()),
	}, nil
}

// toBasis maps the basis document; a nil or empty one answers nil, so an
// ordinary payment request carries no empty object.
func (b *wireBasis) toBasis() *paymentreq.Basis {
	if b == nil {
		return nil
	}
	kind := strings.TrimSpace(b.Kind)
	ref := normRef(b.RefKey)
	if kind == "" && ref == "" && strings.TrimSpace(b.Number) == "" {
		return nil
	}
	return &paymentreq.Basis{
		Kind: kind, Ref: ref,
		Number:   strings.TrimSpace(b.Number),
		Date:     optionalTime(parseOneCTime(b.Date)),
		Amount:   strings.TrimSpace(b.Amount.String()),
		Currency: strings.TrimSpace(b.Currency),
	}
}

// cleanIDs trims and drops blanks, keeping the order 1C sent.
func cleanIDs(in []string) []string {
	var out []string
	for _, id := range in {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// wireAccessList is the full list of employees holding the 1C role.
type wireAccessList struct {
	Employees  []string `json:"employees"`
	AllowEmpty bool     `json:"allowEmpty"`
}

// Access-list failures. The list replaces what is stored, so anything doubtful
// rejects the whole request: a damaged list would take access away from people.
var (
	errAccessListEmpty   = errors.New("employee list is empty")
	errAccessListBadItem = errors.New("employee list has a blank ref")
)

// normalise validates the list and removes duplicates.
func (w wireAccessList) normalise() ([]string, error) {
	if len(w.Employees) == 0 && !w.AllowEmpty {
		return nil, errAccessListEmpty
	}
	seen := make(map[string]struct{}, len(w.Employees))
	out := make([]string, 0, len(w.Employees))
	for _, raw := range w.Employees {
		ref := normRef(raw)
		if ref == "" {
			return nil, errAccessListBadItem
		}
		if _, dup := seen[ref]; dup {
			continue
		}
		seen[ref] = struct{}{}
		out = append(out, ref)
	}
	return out, nil
}

// employee is the normalised form of a Сотрудники row.
type employee struct {
	Ref  string
	Name string
	// Name parts, trimmed; empty when 1C left the field blank.
	LastName   string
	FirstName  string
	MiddleName string
	Email      string
	Phone      string
	Address    string
	BirthDate  time.Time
}

func (w wireEmployee) normalise() (employee, error) {
	ref := normRef(w.RefKey)
	if ref == "" {
		return employee{}, errors.New("Ref_Key is required")
	}
	last, first, middle := nameParts(w)
	return employee{
		Ref:        ref,
		Name:       displayName(first, last, w.Description),
		LastName:   last,
		FirstName:  first,
		MiddleName: middle,
		Email:      strings.ToLower(strings.TrimSpace(w.Email)),
		Phone:      strings.TrimSpace(w.Phone),
		Address:    strings.TrimSpace(w.Address),
		BirthDate:  parseOneCTime(w.BirthDate),
	}, nil
}

// nameParts reads Фамилия / Имя / Отчество, recovering them from Description
// when Имя is blank.
//
// In real 1C data the structured fields are often half-filled — Фамилия set,
// Имя and Отчество empty — while Description carries the full
// "Фамилия Имя Отчество". A three-word Description is split the same way as
// the boot backfill (auth.SplitLegacyName); an explicit field always wins over
// the recovered one.
func nameParts(w wireEmployee) (last, first, middle string) {
	last = strings.TrimSpace(w.Surname)
	first = strings.TrimSpace(w.FirstName)
	middle = strings.TrimSpace(w.Patronymic)
	if first != "" {
		return last, first, middle
	}
	dl, df, dm, ok := auth.SplitLegacyName(w.Description)
	if !ok {
		return last, first, middle
	}
	if last == "" {
		last = dl
	}
	if middle == "" {
		middle = dm
	}
	return last, df, middle
}

// displayName is the person's display form, "Ім'я Прізвище" (auth.DisplayName),
// falling back to Description when no part is known at all — a nameless user
// is worse than one shown in 1C's order until the fields are filled there.
func displayName(first, last, description string) string {
	if n := auth.DisplayName(first, last); n != "" {
		return n
	}
	return strings.TrimSpace(description)
}
