# 1C specification: exchange with the OpsCore influence module

**Agreed with the 1C side on 13.11.2026.** OpsCore task T00d3749a, 1C changes —
Te83cc660. The decisions on questions P1–P12 are in section 10.

**What we are building.** An influence manager picks products and a box for a
blogger in OpsCore; OpsCore checks the constraints against 1C data and queues the
request. 1C takes the request, records it as a `ЗаявкаНаПроведениеМИ` (request to run a
marketing instrument, "MI" below; the instrument is "Bloggers") and creates a
`РасходнаяНакладная` (outgoing invoice) from it with the "Marketing" operation kind,
addressed to the blogger as a counterparty — the same way 1C already ships to
bloggers, with the same MI rules and limits. The warehouse picks the invoice like an
ordinary order. 1C returns statuses and the write-off cost. Separately, 1C sends
products, stock, promo-code sales and the fact of payment for advertising.

**1C always initiates the exchange.** OpsCore never calls 1C. What OpsCore prepares
for 1C (shipment requests) is collected by 1C itself on a schedule and acknowledged.

**The general rules come from the main specification**
(`docs/1C_INTEGRATION_SPEC.md`), unchanged: access and the `X-API-Key` key (section 1);
the three request body forms, body size, idempotency, `?dryRun=1`, the format of dates
and empty references, `Ref_Key` as a GUID string (section 2); error codes, retries and
partial processing (section 8). Below is only what is new.

**Integration parameters live in the site settings.** The exchange is run by the
`Site_OpsCore` driver according to the settings of the `Справочник.Сайты` (sites
catalog) item for OpsCore: warehouses, the price type and anything that has to be added
later (for example, the MI rule) are kept there, not in the global settings of the
infobase.

---

## 1. What has to be done on the 1C side

| # | What | Section |
|---|---|---|
| 1 | `ТоварМаркетинга` from the existing `УровеньГотовности` (`Marketing`, `Tester`, `Tip`); the purchase price from `ЦеныТоваров` by the price type from the site settings | 3, P3 |
| 2 | Market codes `UA` / `EU` / `GB` (later `US`, `CA`) from the product's certification countries instead of `OTHER` | 3, P2 |
| 3 | `ЗапасТриНедели` from the minimum stock per warehouse | 4, P5 |
| 4 | The request number — in the existing `РасходнаяНакладная.ИдентификаторЗаказа`; the quantity in the `Товары` table of `ЗаявкаНаПроведениеМИ`; creating the MI request and the invoice from an OpsCore request | 5, P8 |
| 5 | Scheduled jobs: products, stock, collecting requests, invoices, sales | 2 |
| 6 | An "Ad IDs" table in `ЗаявкаНаОплату`; the basis and the fact of payment in the payment request exchange | 8, P12 |

---

## 2. Schedule

| Flow | Endpoint | When |
|---|---|---|
| Products | `POST /products` | changes every 10 min, full export at night |
| Stock | `POST /stock` | changes every 10–15 min, full export at night |
| Shipment requests | `GET /shipment-requests`, `POST …/{id}/accept`, `POST …/{id}/reject` | every 5 min |
| "Marketing" invoices | `POST /shipment-documents` | on every document change |
| Promo-code sales | `POST /promo-sales` | changes every 30 min + the last 7 days every night |
| Basis and payment | `POST /payment-requests` (extension) | together with the request, as now |

The base URL is the same: `https://ops.example.com/api/v1/integrations/onec`.

**Row order.** Every row carries its change time (`ДатаИзменения`; for stock,
`ДатаРасчета`). A row older than the one OpsCore already has for that key is skipped with
a cause in `reasons`, so a late retry does not roll the data back. Repeating the same row
changes nothing.

---

## 3. `Справочник.Товары` → `POST /products`

The key is the product's `Ref_Key`. Batch limit 2000. Do not send groups
(`IsFolder = true`). Incremental: changed products; at night: all of them, in parts.

| Field | Required | What it is |
|---|---|---|
| `Ref_Key` | **yes** | reference to `Справочник.Товары` (products catalog); in all other flows the product is passed as `Товар_Key` |
| `Code`, `Артикул` | no | code and article number, for search in the module |
| `Description` | **yes** | name |
| `Parent_Key`, `Группа` | no | group and its name |
| `СтатусЖЦ` | **yes** | life cycle: `new` / `active` / `phasing_out` / `excluded` (new / active / phasing out / excluded) — the same codes 1C already returns in MCP. **Not** the card's `Статус` attribute (`Перечисление.ProductStatus`, "Main assortment") — P1 |
| `ДатаСтатусаЖЦ` | no | when the status was set |
| `Рынки` | **yes** | array of codes of the markets the product may be shipped to: `UA`, `EU`, `GB`, later `US`, `CA` — P2 |
| `СертификацияEU` | no | EU certification: `certified` / `in_process` / `not_required` |
| `ДоставкаЗаГраницуЗапрещена` | no | "delivery abroad forbidden", the card attribute as is |
| `ТоварМаркетинга` | **yes** | marketing item: `УровеньГотовности` (readiness level) ∈ {`Marketing`, `Tester`, `Tip`} (`Перечисление.Readiness`) — no new attribute needed, P3 |
| `Себестоимость` | no | cost: the purchase price in UAH — the `ЦеныТоваров` (product prices) register, the price type from the OpsCore site settings (`ЦенаЗакупки`), **only when `ТоварМаркетинга = true`**. Do not send it for other products: OpsCore discards it and records the cause |
| `DeletionMark` | no | `true` — the product is withdrawn |
| `ДатаИзменения` | **yes** | the card's `ДатаИзменения` attribute |

Constraints based on these data **do not block** picking: OpsCore shows a product that is
being phased out, is outside the blogger's market or is low in stock with a warning, and
the manager can add it by giving a reason. So inaccurate data do not stop the work, but
they produce false warnings: freshness matters.

`DELETE /products/{ref}` is the same as `DeletionMark = true`. Nothing is physically
deleted: the shipment history refers to the product.

---

## 4. Stock → `POST /stock`

The key is the pair `Товар_Key` + `Склад_Key`. Batch limit 2000. Stock is sent for the
warehouses from the OpsCore site settings (the `Склады` table; if it is empty, stock is
not sent). The manager chooses the shipping warehouse in the request (`Склад_Key`) from
these warehouses, and OpsCore warns about low stock on that very one — P4.

| Field | Required | What it is |
|---|---|---|
| `Товар_Key` | **yes** | product |
| `Склад_Key`, `Склад` | **yes** / no | warehouse and its name |
| `СвободныйОстаток` | **yes** | free stock: on hand minus reserves (`free_qty` of the `ОстаткиТоваров` register) |
| `ЗапасТриНедели` | **yes** | three-week stock: the product's minimum stock at the warehouse — the `МинимальныеОстаткиТоваров` register, the `Количество` resource (slice of the latest; no record — `0`) — P5 |
| `ДатаРасчета` | **yes** | calculation time |

A product that has run out is sent with `СвободныйОстаток = 0`, not skipped: to OpsCore a
missing row means "unknown".

---

## 5. Shipment requests

### 5.1. `GET /shipment-requests` — collect new ones

Returns the requests that the manager marked "ready to ship" and that 1C has not yet
acknowledged, oldest first, up to 100 at a time.

```json
{ "shipment-requests": [{
  "id": "INF-000123",
  "Дата": "2026-11-20T10:15:00Z",
  "Склад_Key": "…",
  "Блогер": { "id": "b_…", "Ник": "@sample.blogger", "Контрагент_Key": "" },
  "Получатель": { "ФИО": "…", "Телефон": "+48…", "Страна": "PL",
                  "Город": "…", "Индекс": "…", "Адрес": "…" },
  "СпособДоставки": "DHL Express",
  "Товары": [
    { "Товар_Key": "…", "Количество": 3 },
    { "Товар_Key": "…", "Количество": 1, "Коробка": true }
  ],
  "УказанияДляСборки": "…",
  "Рекламы": ["ad_…"],
  "Предупреждения": [{ "Товар_Key": "…", "Правило": "low_stock", "Причина": "…" }]
}] }
```

- `Блогер.Контрагент_Key` (the blogger's counterparty key) is empty for a blogger who has
  not been shipped to yet: 1C creates the counterparty and returns its key in `accept`.
- `Коробка: true` — a decorative box, an ordinary line (one per shipment). The shipping
  box (`Тара`) is not part of the request; the warehouse adds it.
- `Предупреждения` (warnings) are for the warehouse; 1C does not re-check them.
- `Получатель` (recipient) is personal data: do not write it to the scheduled job's logs.
- `СпособДоставки` (delivery method) — a value from the comex scheme (a separate task,
  T45246782).

### 5.2. Algorithm on the 1C side

An OpsCore request is recorded in 1C as a `ЗаявкаНаПроведениеМИ`, just like other
shipments to bloggers: one OpsCore request = one MI request = one invoice. The OpsCore
request number is stored in the invoice's existing `ИдентификаторЗаказа` (order
identifier) attribute, the same way as site order numbers: `"<OpsCore site code>.<id>"`
(`SitesCommon.ComposeOrderId`); lookup is `SitesCommon.FindOrderDocument`. There are no new
attributes for the request number. The invoice refers to the MI request through the
existing `ЗаявкаМИ` attribute.

For each request:

1. Find the invoice by the request number (`FindOrderDocument`). If found, go to step 5
   (the documents were already created but not acknowledged in time).
2. Find or create the blogger counterparty (`Контрагент_Key` is empty — create).
3. In **one transaction**:
   - create and post the `ЗаявкаНаПроведениеМИ`: the "Bloggers from the brand" MI rule
     (OpsCore ships on behalf of the brand, not through a partner; the rule is in the
     OpsCore site settings), `ПрямоеПроведение` (direct run), country —
     `Получатель.Страна`, `Контрагенты` — the blogger, `Товары` — the request lines with
     quantities. Posting records the blogger's participation in the MI (the
     `УчастияВМаркИнструментах` register), so MI limits apply to OpsCore requests too;
   - create a `РасходнаяНакладная` from it: operation kind "Marketing", warehouse
     `Склад_Key`, counterparty — the blogger, lines with quantities from the request at
     the purchase price (`ЦеныТоваров`, the price type from the site settings; a zero
     price becomes 0.01), the picking instructions in the note, `ИдентификаторЗаказа` —
     the request number.
4. If it fails (no rule, a limit, an unknown product, no stock), the transaction is
   rolled back and nothing is left behind → `reject` with the reason, then the next
   request.
5. `accept` with the keys of the invoice and the MI request.

Step 1 and the shared transaction of step 3 are what make collecting safe: a failure
between creating the documents and `accept` does not create a second MI request or
invoice, and there is never an MI request without an invoice.

### 5.3. `POST /shipment-requests/{id}/accept`

```json
{ "Документ_Key": "…", "Номер": "0000000123", "Дата": "2026-11-20T10:20:00",
  "Контрагент_Key": "…", "ЗаявкаМИ_Key": "…" }
```

After `accept` the request in OpsCore is **read-only**: edits are made in 1C and arrive
through section 6.

| Response | Meaning | 1C action |
|---|---|---|
| `200` | accepted; a repeat with the same `Документ_Key` is also `200` | — |
| `409 already_accepted` | the request is already acknowledged with a **different** document | an error in 1C: two documents for one request; mark the extra one for deletion |
| `409 request_cancelled` | the manager cancelled the request after 1C had collected it | mark the created invoice and MI request for deletion |
| `404 not_found` | there is no such request | do not retry |

### 5.4. `POST /shipment-requests/{id}/reject`

```json
{ "Причина": "2 lines are out of stock" }
```

`Причина` (reason) is required (`422 reason_required`). The request returns to the manager
with the reason; once corrected, it appears in `GET` again.

---

## 6. "Marketing" invoice → `POST /shipment-documents`

Send on every change of an invoice created from an OpsCore request (its
`ИдентификаторЗаказа` has the OpsCore site code prefix): status, posting, lines, deletion
mark. The key is `Документ_Key`. Batch limit 500.

```json
{ "shipment-documents": [{
  "Документ_Key": "…",
  "ИДЗаявкиOpsCore": "INF-000123",
  "Номер": "0000000123",
  "Дата": "2026-11-20T10:20:00",
  "Статус_Key": "55555555-5555-5555-5555-555555555555",
  "Статус": "Собрано (готовий)",
  "Проведен": true,
  "DeletionMark": false,
  "НомерТТН": "",
  "Товары": [
    { "Таблица": "Товары", "Товар_Key": "…", "Количество": 3, "Себестоимость": 412.50 },
    { "Таблица": "Материалы", "Товар_Key": "…", "Количество": 1, "Себестоимость": 38.00 }
  ],
  "СебестоимостьИтого": 450.50,
  "ДатаИзменения": "2026-11-20T14:02:11"
}] }
```

| Field | Required | What it is |
|---|---|---|
| `Документ_Key` | **yes** | the same as in `accept` |
| `ИДЗаявкиOpsCore` | **yes** | request number — the invoice's `ИдентификаторЗаказа` without the site code prefix; unknown → skipped with the cause `unknown_request` |
| `Статус_Key`, `Статус` | **yes** | the `Статус` attribute (`Справочник.СтатусыДокумента`, document statuses) as a reference and a name; the sample value means "picked (ready)" — P6 |
| `Стадия` | no | the OpsCore stage for this status: `Код` of the row in the `СтатусыЗаказов` table of the site settings where `СтатусНакладной` = the document status (`picking` / `picked` / `cancelled`); a status without a row — empty, OpsCore shows the name |
| `Проведен` | **yes** | posted; the cost is final only in a posted document |
| `DeletionMark` | no | `true` — the request in OpsCore returns to the manager flagged as "document deleted in 1C" |
| `НомерТТН` | no | waybill number: the document attribute, if filled — P9 |
| `Товары` | **yes** | the lines **after edits in 1C** from the `Товары` (goods) and `Материалы` (materials) tables (`Таблица` — which table the line comes from). Do not send `Тара`. The 1C lines replace the request lines in OpsCore |
| `Товары[].Себестоимость` | no | write-off cost of the line in UAH (for the whole quantity); empty before posting |
| `СебестоимостьИтого` | no | document total; if it does not match the sum of the lines, OpsCore takes the total |
| `ДатаИзменения` | **yes** | the document's `ДатаИзменения` attribute |

The cost is needed for **all** lines, ordinary products included: bloggers are sent more
than marketing items. 1C does not send the delivery cost; it comes from comex.

---

## 7. Promo-code sales → `POST /promo-sales`

One row per sale or return document with a filled `Промокод` (promo code). The key is
`Документ_Key`. Batch limit 2000. From these rows OpsCore calculates a blogger's ROMI for
the selected period; the "promo code → blogger" link is stored by OpsCore.

| Field | Required | What it is |
|---|---|---|
| `Документ_Key` | **yes** | `РасходнаяНакладная` (it already has `Промокод`). A return is the same `РасходнаяНакладная` with the `Возврат` operation kind: it is entered on the basis of the sale and copies its `Промокод` |
| `ВидДокумента` | **yes** | document kind: `Реализация` (sale; operation kind `Продажа`) / `Возврат` (return; operation kind `Возврат`). Other operation kinds and retail receipts are not sent — P10 |
| `Номер`, `Дата` | **yes** | number and date; the period is filtered by `Дата` |
| `Промокод` | **yes** | as recorded in the document |
| `Выручка` | **yes** | revenue in UAH, excluding VAT: the document's `Товары.СуммаБезНДС` total (P11) |
| `Себестоимость` | **yes** | cost of the document's sold goods in UAH |
| `Канал` | no | `КаналПродаж` (sales channel), name |
| `DeletionMark` | no | `true` — the row is excluded from all totals |
| `ДатаИзменения` | **yes** | document attribute |

Returns carry negative `Выручка` and `Себестоимость`, so the period total subtracts them.
1C converts the currency to hryvnias. These data do not reach the OpsCore knowledge graph
or MCP.

Schedule: documents changed in the last 30 min, plus every night all documents of the last
7 days, to pick up edits and returns on older sales.

---

## 8. Payment request for advertising: basis and fact of payment

There is no new endpoint: the `ЗаявкаНаОплату` rows that 1C already sends to
`POST /payment-requests` (main specification, section 13) get new fields. The other rules
of section 13 are unchanged, 13.2 in particular: a row is always sent whole.

| New field | Required | What it is |
|---|---|---|
| `Основание` | no | basis: the request's existing `ДокументОснование` attribute; absent if not filled |
| `Основание.Вид` | yes, if `Основание` is present | kind: `СчетНаОплату` (invoice for payment) / `ПриобретениеУслуг` (service acceptance act) — P12 |
| `Основание.Документ_Key`, `Номер`, `Дата` | yes | the basis document |
| `Основание.Сумма`, `Валюта` | no | the request's existing `СуммаДокументаОснования`, `ВалютаДокументаОснования` attributes (amount and currency) |
| `IDРекламы` | no | the request's new "Ad IDs" table: an array of identifiers of the OpsCore ads (`ad_…`) covered by the payment |
| `Оплачено` | no | paid: there is a posted `КассовыйОрдер` (cash order, outgoing) with `ДокументОснование` = this request — P12 |
| `ДатаОплаты` | no | date of the latest such order |
| `СуммаUAH` | no | sum of all such orders in hryvnias |

Posting, changing or marking an order for deletion sends the request again.

An ad in OpsCore is marked as paid when a request arrives with its identifier in
`IDРекламы` and `Оплачено = true`. There is no manual confirmation in OpsCore.

---

## 9. Checking

- **`?dryRun=1`** — for every new `POST`, as before.
- **`GET /health`** gets an influence module block: the time and count of the latest
  `products` and `stock`, and also the problems `unknown_product` (stock or an invoice
  line for an unknown product → send the product), `unknown_request`, `unknown_promo` (a
  promo code no blogger has — a question for the manager, not for 1C), `unknown_ad`, and
  requests acknowledged more than 24 h ago without a single `shipment-documents` row.
- **Read-back** `GET /products`, `GET /stock` — for the daily reconciliation of the set of
  keys, as in section 7.2 of the main specification. **Implemented.** The response is
  `{"products": […]}` / `{"stock": […]}`, a row has only the key and a name for
  recognition: `Ref_Key`, `Code`, `Артикул`, `Description` for a product, `Товар_Key`,
  `Склад_Key`, `Склад` for stock. Only live rows are returned: a retired product is not
  returned, nor is its stock, because on a full export the driver retires
  (`DELETE /products/{ref}`) everything missing from its selection. If the module is not
  configured on the server: 503 `module_unavailable`, not an empty list.

---

## 10. Questions for 1C

All items were agreed on 13.11.2026.

| # | Question | What we see in the 1C infobase | Decision |
|---|---|---|---|
| P1 | Where the product's life-cycle status comes from | the card has `Товары.Статус` = "Main assortment" (`ProductStatus`), while new / active / phasing out / excluded with the change date is returned by 1C in MCP from another place | send the same code as in MCP, as `СтатусЖЦ`; a status change must get into the product increment |
| P2 | Market codes | currently `UA` / `EU` / `OTHER` — temporary `MCP.ProductMarkets` logic based only on `ДоставкаЗаГраницуЗапрещена`; the product has a `СтраныСертификации` (certification countries) table | `Рынки` = `UA` + certification countries reduced to `EU` / `GB` (later `US`, `CA`); `ДоставкаЗаГраницуЗапрещена` → `UA` only |
| P3 | `ТоварМаркетинга` | there is no separate attribute, but there is `УровеньГотовности` (`Перечисление.Readiness`) with the values `Marketing`, `Tester`, `Tip` | `ТоварМаркетинга` = `УровеньГотовности` ∈ {`Marketing`, `Tester`, `Tip`}; purchase price — `ЦеныТоваров`, the price type from the site settings (`ЦенаЗакупки`) |
| P4 | Warehouses | there is a "Marketing (Poland)" warehouse | warehouses from the OpsCore site settings in 1C; the shipping warehouse is in the request |
| P5 | `ЗапасТриНедели` | the `МинимальныеОстаткиТоваров` register has the minimum (`Количество`) and the recommended stock | the minimum stock |
| P6 | Invoice statuses | `Статус` — `Справочник.СтатусыДокумента` (e.g. `Собрано (готовий)`) | the mapping of statuses to stages is in the `СтатусыЗаказов` table of the OpsCore site settings, 1C sends `Стадия` |
| P7 | Where the decorative box goes | the invoice has three tables: `Товары`, `Материалы` (gifts), `Тара` (shipping) | the decorative box goes into `Товары` or `Материалы`, at 1C's discretion; `Тара` is not counted |
| P8 | An MI request for an OpsCore request | 1C already has shipments to bloggers: `ЗаявкаНаПроведениеМИ` with the "Bloggers from the brand" / "from partners" MI, the "Marketing" invoice is created from it (`РасходнаяНакладная.ЗаявкаМИ`); the MI request's `Товары` table has no quantity, the invoice made from it is filled with 1 pc. at 0.01 | OpsCore request → `ЗаявкаНаПроведениеМИ` → invoice (section 5.2). The request number goes in `РасходнаяНакладная.ИдентификаторЗаказа` (`"<site code>.<id>"`, as for sites); the only new thing is the `Количество` column in the MI request's `Товары`; the "Marketing" operation kind already exists; the "Bloggers from the brand" MI rule is in the site settings; the invoice lines are at the purchase price (zero — 0.01) |
| P9 | `НомерТТН` | the invoice has the attribute | who fills it in for shipments to bloggers; if 1C knows it, send it; the delivery status comes from comex anyway |
| P10 | Return document | there is no separate document: a return is a `РасходнаяНакладная` with the `Возврат` operation kind, on the basis of the sale, `Промокод` is copied | only `Продажа` and `Возврат`; retail receipts are not sent |
| P11 | Revenue with or without VAT | the header has no document amount attributes; there are `Товары.СуммаБезНДС` / `СуммаСНДС` (amount without / with VAT) | without VAT: the `Товары.СуммаБезНДС` total |
| P12 | Basis and fact of payment | the request has `ДокументОснование` (any document) with an amount and currency; `СчетНаОплату` exists, a "service act" does not; there is no "Ad IDs" attribute; `СтатусЗаявки` has no "Paid under contract", and no payment document refers to `ЗаявкаНаОплату` | separate fields `Оплачено`, `ДатаОплаты`, `СуммаUAH`, an "Ad IDs" table in the request. The service act is `ПриобретениеУслуг`. The fact of payment is a posted `КассовыйОрдер` on the basis of the request |

---

## 11. Acceptance checklist

- [ ] A full product export goes through without `skipped`; a product without
  `ТоварМаркетинга` has no `Себестоимость`.
- [ ] A change of a product's life-cycle status or market reaches OpsCore within 10 min.
- [ ] A product with zero stock arrives as a row with `0`.
- [ ] A request is collected, the invoice is created, `accept` has gone through;
  collecting the same request again does not create a second invoice (test by disabling
  `accept`).
- [ ] `reject` with a reason returns the request to the manager.
- [ ] Editing the invoice lines in 1C changes the request lines in OpsCore.
- [ ] After posting, the cost arrives for every line and in total.
- [ ] A return on a promo-code sale reduces the period total.
- [ ] A paid request with an ad ID marks the ad as paid.
- [ ] `GET /health` shows no influence block problems after the first day of exchange.
