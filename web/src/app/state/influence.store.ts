import { Injectable, inject, signal } from '@angular/core';
import { Observable, finalize, map, tap } from 'rxjs';

import { ApiService } from '../core/api.service';

/** Lifecycle codes 1C exposes (СтатусЖЦ), mirrored from api/internal/influence. */
export type ProductStatus = 'new' | 'active' | 'phasing_out' | 'excluded';

/** EU certification states, as 1C exposes them. */
export type ProductCert = 'certified' | 'in_process' | 'not_required';

/** Free and minimum stock of one product on one warehouse. */
export interface StockRow {
  warehouseRef: string;
  warehouse?: string;
  free: number;
  threeWeeks: number;
  calculatedAt: string;
}

/** A product as the module reads it: 1C owns every field here. */
export interface InfluenceProduct {
  ref: string;
  code?: string;
  article?: string;
  name: string;
  group?: string;
  status: string;
  markets?: string[];
  euCert?: string;
  /** @deprecated legacy — availability comes from `markets`; shown nowhere, to be removed. */
  noForeignShipping?: boolean;
  marketing: boolean;
  /** UAH, and only for a marketing item — the regular range has no stored cost. */
  cost?: number;
  hasSample?: boolean;
  retired?: boolean;
  changedAt: string;
  stock?: StockRow[];
  /** Computed by the server: a sample exists, so content can be ordered. */
  readyForContent?: boolean;
  /** Computed by the server: something is free on a warehouse, so it can go out. */
  readyForAds?: boolean;
}

/** The last read of the product team's «Є зразок» column. */
export interface SampleReport {
  at?: string;
  rows?: number;
  marked?: number;
  cleared?: number;
  unmatched?: string[];
  unmatchedTotal?: number;
  error?: string;
}

/** One component of an ad's score, as the "why" panel shows it. */
export interface ScorePart { key: string; points: number; max: number; detail?: string; }

export interface AdScore { value: number; parts?: ScorePart[]; preliminary?: boolean; why?: string; }

/** What 1C says about paying for one ad. */
export interface AdPayment {
  requestRef?: string;
  basisKind?: string;
  basisNumber?: string;
  basisDate?: string;
  status?: string;
  paid?: boolean;
  paidAt?: string;
  /** This ad's share of the payment, in UAH. */
  paidUah?: number;
  /** How many ads that payment covered. */
  shared?: number;
}

/** An ad: what was planned, what came out, what it cost, how good it was. */
/** The pult's stages in its order (the server's influence.Stages). */
export const AD_STAGES = ['planned', 'agreed', 'brief', 'shipped', 'published', 'evaluated', 'cancelled'] as const;
export type AdStage = (typeof AD_STAGES)[number];

/** What an ad's package came to (the pult's pkgInfo), computed by the server. */
export interface AdPackage {
  currency?: string;
  id: string;
  planned: number;
  ads: number;
  extra: number;
  pending: number;
  counted: number;
  total?: number;
}

/** The plan form's package, sent with a new ad (POST /influence/ads). */
export interface AdPackageReq {
  count?: number;
  minOne?: boolean;
  packageTotal?: number;
}

export interface InfluenceFormulaSettings {
  base: string;
  evalDays: number;
  warnPct: number;
  defaultCpv: number;
  refPct: number;
  refPayDays: number;
}

export interface Ad {
  base?: string;
  measuredFact?: Ad['fact'];
  feeBase?: number | null;
  adCost?: number | null;
  snapDays?: number[];
  snaps?: { day: number; views?: number; hasViews?: boolean }[];
  splitCount?: number;
  id: string;
  bloggerId: string;
  bloggerHandle?: string;
  bloggerName?: string;
  /** The blogger's one permanent promo code (C9); the pult kept one per ad. */
  bloggerPromo?: string;
  country?: string;
  month: string;
  /** The pult's id of the integration this ad was moved from. */
  sourceId?: string;
  /** When the ad entered the plan — the order «date added» reads. */
  createdAt?: string;
  stage: AdStage;
  /** One of AD_KINDS; empty is an advert. */
  kind?: string;
  deal?: 'payment' | 'barter' | 'referral' | '';
  plannedDate?: string;
  publishedAt?: string;
  postUrl?: string;
  fee?: number;
  barterValue?: number;
  /** The parcel (request id) this ad went in; 1C's write-off cost is split by it. */
  shipmentId?: string;
  goodsCost?: number;
  boxCost?: number;
  deliveryCost?: number;
  blockSize?: number;
  expectedViews?: number;
  fact?: { views?: number; likes?: number; comments?: number; reactions?: boolean; at?: string; manual?: boolean };
  /** The pult's «знімок тільки для ER»: engagement when day 14 has no reactions. */
  erSnap?: { at?: string; views?: number; likes?: number; comments?: number; reactions?: boolean };
  contentScore?: number;
  /** «Чекаємо контент»: yes / no, empty while undecided. */
  waitContent?: 'yes' | 'no' | '';
  /** «Share content»: no (the default), yes, or na — weak content is not shared. */
  shareContent?: 'no' | 'yes' | 'na' | '';
  promoSales?: number;
  promoProfit?: number;
  payment?: AdPayment;
  note?: string;
  /** Everything below is computed by the server on every read. */
  cost?: number | null;
  parcelShare?: number;
  planCpv?: number;
  factCpv?: number;
  cpm?: number;
  er?: number;
  erBroken?: boolean;
  /** ER was read off the ER snapshot. */
  erFromSnap?: boolean;
  evalDate?: string;
  /** The latest snapshot's views while the 14th day's fact is still ahead. */
  liveViews?: number;
  score?: AdScore;
  verdict?: 'effective' | 'on_the_edge' | 'expensive' | 'no_goal' | '';
  romi?: number;
  updatedAt?: string;
  updatedBy?: string;
  /** The card's fields (T2a046db6). */
  planFrom?: string;
  pubManual?: boolean;
  urlManual?: boolean;
  brandPage?: string;
  /** The price agreed with the blogger in its currency; fee is the UAH it is counted in. */
  price?: number;
  currency?: string;
  promo?: string;
  promoResult?: string;
  refOn?: boolean;
  refMin?: number;
  refFrom?: string;
  refTo?: string;
  refPaidAt?: string;
  materials?: string;
  ttn?: string;
  /** Computed for the card on every read. */
  bloggerAvgViews?: number;
  goalCpv?: number | null;
  planFromEff?: string;
  planToEff?: string;
  expectedPage?: string;
  refShown?: boolean;
  referral?: { sales: number; bonus: number; min: number; pay: number; due?: string; paid?: boolean; paidAt?: string; status?: 'paid' | 'late' | 'waiting' };
  /** A package (Tb0506767): ads agreed for one price, the first ad's id. */
  packageId?: string;
  packagePlanned?: number;
  packageTotal?: number;
  minOne?: boolean;
  watchUntil?: string;
  /** An ad beyond the package's plan, and the manager's decision on it. */
  extra?: boolean;
  extraState?: 'pending' | 'ok' | 'rejected';
  /** The month the ad was planned in before it moved to `month`. */
  movedFrom?: string;
  movedAt?: string;
  /** The brand page the blogger tagged, as the tracker read it. */
  tagPage?: string;
  /** Computed on every read: the package as a whole, the wrong-page flag,
   *  and whether this row is an ad moved out of the month being read. */
  package?: AdPackage;
  pageIssue?: { expected: string; tagged: string[]; byDefault?: boolean; sig: string };
  movedOut?: boolean;
  track?: AdTrack;
  lateDays?: number;
}

/** What is owed on referral terms, over every month (GET /influence/ads/referrals). */
export interface AdReferrals {
  refPct: number;
  refPayDays: number;
  ads: Ad[];
}

/** Where an ad's post stands, read off its dates by the server. */
export interface AdTrack {
  state: string;
  tone?: '' | 'ok' | 'warn' | 'bad' | 'acc';
  day?: number;
  of?: number;
  late?: number;
  from?: string;
}

/** A month's plan against its fact, for one country. */
export interface AdSummary {
  currency?: string;
  month: string;
  country?: string;
  goalCpv?: number | null;
  plannedCpv?: number;
  factCpv?: number;
  countryEr?: number;
  plannedBudget: number | null;
  spentBudget: number | null;
  plannedViews: number;
  factViews: number;
  goalViews?: number;
  goalBudget?: number | null;
  /** The 14th-day fact of the ads that are out. */
  outViews?: number;
  ads: number;
  published: number;
  withFact: number;
  /** The «Разом» row of the ads table, over the ads listed. */
  table?: AdTotals;
}

/** The «Разом» row under «Хто робить рекламу / звіт», server-computed. */
export interface AdTotals {
  bloggers: number;
  ads: number;
  out: number;
  fee: number | null;
  cost: number | null;
  expected: number;
  factViews: number;
  factExpected: number;
  withFact: number;
  er?: number;
  planCpv?: number;
  factCpv?: number;
  stages: Record<string, number>;
  waitYes: number;
  waitNo: number;
  contentAvg?: number;
  contented: number;
  scoreAvg?: number;
  scored: number;
  shareYes: number;
  shareNa: number;
  promo: number;
  sales: number;
  paid: number;
}

/** One column of the «Динаміка» block — a month of one country's
 *  published ads, or the window's total (no month). Server-computed. */
export interface DynMonth {
  month: string;
  ads: number;
  bloggers: number;
  views: number;
  spent: number | null;
  /** Weighted price per view; absent until some ad has cost and views. */
  cpv?: number;
}

export interface AdDynamics {
  currency?: string;
  month: string;
  /** The country the block is about; empty when nothing was published. */
  country: string;
  /** Countries with published ads in the window — the block's picker. */
  countries: string[];
  rows: DynMonth[];
  total: DynMonth;
}

export interface AdGoals {
  month: string;
  currency?: string;
  /** The month's goals are typed and shown in the plan's own currency. */
  planCurrency?: string;
  updatedAt?: string;
  /** The countries' order in the plan table (▲ ▼); a month's only. */
  order?: string[];
  rows: GoalRow[];
  total: GoalRow;
}

/** «Наразі заплановано: формат» — the pult's sFmt. */
export type PlanFormat = 'paid' | 'barter' | 'mixed';

/** A plan cell the table saves, by the plan row's JSON name. */
export type PlanCell = 'count' | 'reach' | 'budget' | 'sCount' | 'sReach' | 'sBudget' | 'fCount' | 'fReach' | 'fBudget';

/** A country's line of the plan table (plan spec §2): the plan as
 *  typed, «Наразі заплановано» as typed, and «Факт» — typed, else the ads'
 *  figures — with its «% виконання». Every figure is the server's. */
export interface GoalRow extends AdSummary {
  bloggers: number;
  outBloggers: number;
  planBudget?: number;
  planCpv?: number | null;
  count?: number;
  sCount?: number;
  sReach?: number;
  sFmt?: PlanFormat;
  sBudget?: number;
  sCpv?: number;
  fCount?: number;
  fReach?: number;
  fBudget?: number;
  factBloggers: number;
  factReach: number;
  factSpent: number | null;
  factCpvRow?: number | null;
  /** fact ÷ plan; absent where the plan sets nothing. */
  pctBloggers?: number;
  pctViews?: number;
  pctCpv?: number;
}

/** One blogger the «Рекомендації Claude» block offers (GET /influence/ads/recommend). */
export interface RecRow {
  bloggerId: string;
  handle: string;
  name?: string;
  views: number;
  viewsSrc: 'history' | 'claude' | 'claudeLow' | 'card';
  viewsN?: number;
  price: number;
  cpv: number;
  goalDiff: number;
  times: number;
  effective?: number;
  longTerm?: boolean;
  recent?: boolean;
  content?: { value: number; n: number; manual?: boolean };
  /** What «+ В план» creates the ad with. */
  planPrice: number;
  planCurrency: string;
  deal?: Ad['deal'];
}

/** One country's card in the block; every figure is the server's. */
export interface Recommendation {
  currency?: string;
  totalCpv?: number;
  country: string;
  goalViews?: number;
  goalBudget?: number | null;
  goalCpv: number | null;
  plannedViews: number;
  plannedBudget: number | null;
  gap?: number;
  left?: number;
  done?: boolean;
  picked: number;
  pickedViews: number;
  pickedBudget: number;
  rows: RecRow[];
  totalViews: number;
  totalBudget: number;
  skipped: { stop: number; incomplete: number; bad: number; noData: number };
}

/** A blogger's return over a period, from the sales made with their code. */
export interface Romi {
  bloggerId: string;
  promo?: string;
  from: string;
  to: string;
  value?: number;
  known: boolean;
  adCost: number | null;
  ads: number;
  documents: number;
  returns: number;
  /** Present only for a head of department and above (F3). */
  revenue?: number;
  cost?: number;
  profit?: number;
  financials: boolean;
}

/** A warehouse a parcel can ship from (derived from the stock 1C sends). */
export interface Warehouse { ref: string; name: string; }

/** One rule that fired on a product while picking. */
export interface PickWarning { rule: string; detail?: string; }

/** An earlier parcel a product went in. */
export interface Sent { requestId: string; at: string; planned?: boolean; }

export interface RequestItem { productRef: string; qty: number; box?: boolean; }

/** A line of the picking list with everything the screen shows. */
export interface RequestLine extends RequestItem {
  name?: string;
  article?: string;
  warnings?: PickWarning[];
  reason?: string;
  recent?: Sent[];
}

/** One line of the 1C document, after whatever was edited there. */
export interface ShipmentLine {
  table?: string;
  productRef: string;
  name?: string;
  qty: number;
  cost?: number;
}

/** The РасходнаяНакладная 1C made for a parcel. */
export interface ShipmentDoc {
  key: string;
  number?: string;
  date?: string;
  statusKey?: string;
  status?: string;
  stage?: string;
  posted?: boolean;
  deleted?: boolean;
  ttn?: string;
  lines?: ShipmentLine[];
  costTotal?: number;
  costNote?: string;
  changedAt?: string;
}

export interface ShipmentRequest {
  id: string;
  bloggerId: string;
  warehouseRef?: string;
  warehouse?: string;
  items: RequestItem[];
  assemblyNote?: string;
  status: 'draft' | 'ready' | 'taken' | 'canceled';
  readyAt?: string;
  takenAt?: string;
  documentNo?: string;
  rejectReason?: string;
  doc?: ShipmentDoc;
  createdAt: string;
  createdBy?: string;
  blogger?: { id: string; handle: string; name?: string; country?: string; market?: string };
  lines?: RequestLine[];
}

/** A line of «Відправки»: a blogger's live ads of one month, as the server
 *  grouped and priced them. */
export interface ShipRow {
  month: string;
  bloggerId: string;
  handle?: string;
  name?: string;
  country?: string;
  date?: string;
  ads: number;
  lead: string;
  deal?: string;
  stage?: string;
  requests?: string[];
  warehouse?: string;
  materials?: string[];
  ttns?: string[];
  adCost: number | null;
  goods: number;
  delivery: number;
  total: number | null;
}

export interface ShipTotals { count: number; adCost: number | null; goods: number; delivery: number; total: number | null }

export interface ProductCheck {
  product: InfluenceProduct;
  warnings?: PickWarning[];
  recent?: Sent[];
  market?: string;
}

/** Which directory a transfer file carries. */
/** A blogger's line under a country of «Реклама за країнами». */
export interface PlanAdsBlogger {
  bloggerId: string;
  handle: string;
  name?: string;
  followers?: number;
  deal?: string;
  avgViews?: number;
  ads: number;
  pay: number;
  adId: string;
}

export interface PlanAdsCountry {
  country: string;
  bloggers: PlanAdsBlogger[];
  ads: number;
  pay: number;
}

export interface PlanAdsAnswer {
  month: string;
  currency: string;
  order?: string[];
  countries: PlanAdsCountry[];
}

export type TransferEntity = 'bloggers' | 'countries' | 'plans' | 'ads' | 'countryPartners' | 'quarters' | 'countryNotes' |
  'contentNew' | 'contentOrders' | 'contentTiktok' | 'settings' | 'styleExamples';

export interface TransferRow {
  line: number;
  key: string;
  /** `delete` only for plans: a country the file leaves out of a month it names. */
  action: 'create' | 'update' | 'unchanged' | 'skip' | 'delete';
  fields?: string[];
  reason?: string;
}

export interface TransferPlan {
  entity: TransferEntity;
  rows: TransferRow[];
  create: number;
  update: number;
  unchanged: number;
  skipped: number;
  delete?: number;
  /** Deleted plan rows that carried a fact typed by hand. */
  deletedFacts?: number;
  applied?: number;
}

export interface SampleStatus {
  configured: boolean;
  report: SampleReport;
}

export interface ProductFilter {
  q?: string;
  market?: string;
  marketing?: boolean;
}

/**
 * The Marketing section's catalogue: products and their stock, both pushed in
 * from 1C. Read-only here — 1C is the source of truth and nothing in OpsCore
 * writes these rows.
 */
@Injectable({ providedIn: 'root' })
export class InfluenceStore {
  private readonly api = inject(ApiService);

  private readonly _products = signal<readonly InfluenceProduct[]>([]);
  private readonly _loading = signal(false);
  private readonly _failed = signal(false);

  readonly products = this._products.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly failed = this._failed.asReadonly();

  loadProducts(filter: ProductFilter = {}): Observable<readonly InfluenceProduct[]> {
    const params: Record<string, string> = {};
    if (filter.q) params['q'] = filter.q;
    if (filter.market) params['market'] = filter.market;
    if (filter.marketing) params['marketing'] = '1';

    this._loading.set(true);
    this._failed.set(false);
    return this.api.get<{ products: InfluenceProduct[] }>('/influence/products', params).pipe(
      map((r) => (Array.isArray(r?.products) ? r.products : [])),
      tap({
        next: (rows) => this._products.set(rows),
        error: () => this._failed.set(true),
      }),
      finalize(() => this._loading.set(false)),
    );
  }

  /** When the «Є зразок» column was last read, and what did not match. */
  samples(): Observable<SampleStatus> {
    return this.api.get<SampleStatus>('/influence/samples');
  }

  /** Read it again now, beside the scheduled run. */
  syncSamples(): Observable<SampleStatus> {
    return this.api.post<SampleStatus>('/influence/samples/sync', {});
  }
}

/** A blogger card. The delivery details are never in it — they have their own
 *  request, because they are sealed in the database (I4). */
/** Claude's average over the blogger's last reels: `used` of `n`, `cut` outliers left out. */
export interface ClaudeViews {
  avg: number;
  n?: number;
  used?: number;
  cut?: number;
  from?: string;
  to?: string;
  at?: string;
  note?: string;
}

export interface Blogger {
  id: string;
  handle: string;
  name?: string;
  status?: '' | 'active' | 'talks' | 'stop';
  type?: '' | 'blogger' | 'teacher' | 'master' | 'studio';
  country?: string;
  city?: string;
  niche?: string;
  contact?: string;
  followers?: number;
  followersAt?: string;
  followersSrc?: string;
  followersPrev?: number;
  avgViews?: number;
  claudeViews?: ClaudeViews;
  tiktokViews?: number;
  er?: number;
  currency?: string;
  priceReels?: number;
  priceCollab?: number;
  pricePost?: number;
  priceStories?: number;
  priceNote?: string;
  quality?: '' | 'top' | 'avg' | 'bad' | 'none';
  rating?: number;
  contentManual?: number;
  longTerm?: boolean;
  notes?: string;
  /** One permanent code per blogger; 1C reports sales against it (C9). */
  promoCode?: string;
  hasShipping?: boolean;
  shipAt?: string;
  oldHandles?: string[];
  /** Cards folded into this one by a rename; on such a card, where it went. */
  mergedFrom?: string[];
  mergedInto?: string;
  archived?: boolean;
  updatedAt?: string;
  updatedBy?: string;
  source?: string[];
  /** Computed by the server for the card: the selection check, the price
   *  from the latest ad and what the card lacks. Only on a single read. */
  card?: BloggerCard;
}

export interface BloggerCard {
  criteria: { key: 'followers' | 'views'; min: number; ok: boolean; na?: boolean }[];
  price?: { value: number; currency: string; at: string; adId: string };
  missing: ('country' | 'followers' | 'avgViews' | 'price')[];
}

/** Where a parcel goes. Read and written through its own endpoint. */
export interface Shipping {
  country?: string;
  name?: string;
  surname?: string;
  code?: string;
  phone?: string;
  city?: string;
  zip?: string;
  addr?: string;
  email?: string;
  note?: string;
  raw?: string;
}

export interface Country {
  code: string;
  startAt?: string;
  partnersNotifiedAt?: string;
  partnerUrl?: string;
  notes?: string;
  focus?: boolean;
  bloggers?: number;
  updatedAt?: string;
}

/** A blogger in the country card, with the price the server worked out. */
export interface CountryBlogger {
  id: string;
  handle: string;
  status?: string;
  followers?: number;
  avgViews?: number;
  claudeAvg?: number;
  price?: { value: number; currency: string; at?: string; source: 'ad' | 'manual' };
  barter?: boolean;
  ads: number;
}

export interface CountryCard {
  country: Country;
  /** Bloggers with at least one integration in this country. */
  worked: number;
  bloggers: CountryBlogger[];
}

export interface PlanRow {
  reach?: number;
  budget?: number;
  cpv?: number;
}

export interface Plan {
  month: string;
  currency?: string;
  rows?: Record<string, PlanRow>;
  goals?: string;
  updatedAt?: string;
  updatedBy?: string;
}

export interface BloggerFilter {
  q?: string;
  country?: string;
  status?: string;
  type?: string;
  archived?: boolean;
  limit?: number;
}

/** The currencies a price may be in, mirrored from influence.Currencies. */
export const INFLUENCE_CURRENCIES = ['EUR', 'UAH', 'USD', 'PLN', 'GBP', 'CZK', 'RON', 'HUF', 'KZT', 'MDL', 'GEL'] as const;

/**
 * The directories the marketing team keeps itself: bloggers, countries and the
 * monthly plans. Unlike the catalogue above, these are OpsCore's own data and
 * everyone who may open the section may write them.
 */
@Injectable({ providedIn: 'root' })
export class InfluenceDirectoryStore {
  private readonly api = inject(ApiService);

  private readonly _bloggers = signal<readonly Blogger[]>([]);
  readonly bloggers = this._bloggers.asReadonly();

  listBloggers(filter: BloggerFilter = {}): Observable<readonly Blogger[]> {
    const params: Record<string, string> = {};
    if (filter.q) params['q'] = filter.q;
    if (filter.country) params['country'] = filter.country;
    if (filter.status) params['status'] = filter.status;
    if (filter.type) params['type'] = filter.type;
    if (filter.archived) params['archived'] = '1';
    if (filter.limit) params['limit'] = String(filter.limit);
    return this.api.get<{ bloggers: Blogger[] }>('/influence/bloggers', params).pipe(
      map((r) => (Array.isArray(r?.bloggers) ? r.bloggers : [])),
      tap((rows) => this._bloggers.set(rows)),
    );
  }

  getBlogger(id: string): Observable<Blogger> {
    return this.api.get<Blogger>(`/influence/bloggers/${encodeURIComponent(id)}`);
  }

  createBlogger(body: Partial<Blogger>): Observable<Blogger> {
    return this.api.post<Blogger>('/influence/bloggers', body);
  }

  /** `merge` confirms a rename onto a handle another card holds: this card
   *  folds into that one, which is what comes back. */
  updateBlogger(id: string, body: Partial<Blogger>, merge = false): Observable<Blogger> {
    return this.api.put<Blogger>(`/influence/bloggers/${encodeURIComponent(id)}${merge ? '?merge=1' : ''}`, body);
  }

  archiveBlogger(id: string): Observable<void> {
    return this.api.delete<void>(`/influence/bloggers/${encodeURIComponent(id)}`);
  }

  getShipping(id: string): Observable<{ shipping: Shipping; shipAt?: string }> {
    return this.api.get<{ shipping: Shipping; shipAt?: string }>(
      `/influence/bloggers/${encodeURIComponent(id)}/shipping`,
    );
  }

  saveShipping(id: string, body: Shipping): Observable<{ shipping: Shipping; shipAt?: string }> {
    return this.api.put<{ shipping: Shipping; shipAt?: string }>(
      `/influence/bloggers/${encodeURIComponent(id)}/shipping`, body,
    );
  }

  warehouses(): Observable<Warehouse[]> {
    return this.api.get<{ warehouses: Warehouse[] }>('/influence/warehouses').pipe(
      map((r) => (Array.isArray(r?.warehouses) ? r.warehouses : [])),
    );
  }

  /** «Відправки» for a month, a quarter (YYYY-Qn) or a year. */
  shipments(period: string, country = ''): Observable<{ rows: ShipRow[]; total: ShipTotals }> {
    const params: Record<string, string> = { period };
    if (country) params['country'] = country;
    return this.api.get<{ rows: ShipRow[] | null; total: ShipTotals }>('/influence/shipments', params).pipe(
      map((r) => ({ rows: r?.rows ?? [], total: r?.total ?? { count: 0, adCost: 0, goods: 0, delivery: 0, total: 0 } })),
    );
  }

  listRequests(filter: { blogger?: string; status?: string } = {}): Observable<ShipmentRequest[]> {
    const params: Record<string, string> = {};
    if (filter.blogger) params['blogger'] = filter.blogger;
    if (filter.status) params['status'] = filter.status;
    return this.api.get<{ requests: ShipmentRequest[] }>('/influence/requests', params).pipe(
      map((r) => (Array.isArray(r?.requests) ? r.requests : [])),
    );
  }

  createRequest(bloggerId: string): Observable<ShipmentRequest> {
    return this.api.post<ShipmentRequest>('/influence/requests', { bloggerId });
  }

  getRequest(id: string): Observable<ShipmentRequest> {
    return this.api.get<ShipmentRequest>(`/influence/requests/${encodeURIComponent(id)}`);
  }

  /** The whole picking list at once: the server re-checks every line and
   *  refuses one whose warnings nobody explained. */
  saveRequest(id: string, body: {
    warehouseRef?: string; warehouse?: string; assemblyNote?: string;
    items: { productRef: string; qty: number; box?: boolean; reason?: string }[];
  }): Observable<ShipmentRequest> {
    return this.api.put<ShipmentRequest>(`/influence/requests/${encodeURIComponent(id)}`, body);
  }

  readyRequest(id: string): Observable<ShipmentRequest> {
    return this.api.post<ShipmentRequest>(`/influence/requests/${encodeURIComponent(id)}/ready`, {});
  }

  deleteRequest(id: string): Observable<void> {
    return this.api.delete<void>(`/influence/requests/${encodeURIComponent(id)}`);
  }

  /** What the rules say about one product before it is added. */
  checkProduct(q: { blogger: string; product: string; warehouse?: string; qty?: number; request?: string }):
    Observable<ProductCheck> {
    const params: Record<string, string> = { blogger: q.blogger, product: q.product };
    if (q.warehouse) params['warehouse'] = q.warehouse;
    if (q.qty) params['qty'] = String(q.qty);
    if (q.request) params['request'] = q.request;
    return this.api.get<ProductCheck>('/influence/requests/check', params);
  }

  listAds(q: { month?: string; country?: string; blogger?: string } = {}):
    Observable<{ ads: Ad[]; other?: Ad[]; settings: InfluenceFormulaSettings; summary: AdSummary }> {
    const params: Record<string, string> = {};
    if (q.month) params['month'] = q.month;
    if (q.country) params['country'] = q.country;
    if (q.blogger) params['blogger'] = q.blogger;
    return this.api.get<{ ads: Ad[]; other?: Ad[]; settings: InfluenceFormulaSettings; summary: AdSummary }>('/influence/ads', params);
  }

  /** The month's goals against its fact, a row per country — the «Цілі»
   *  block. The server computes every figure, here as everywhere: the screen
   *  only lays them out. */
  adGoals(month: string): Observable<AdGoals> {
    return this.api.get<AdGoals>('/influence/ads/goals', { month });
  }

  /** Saves cells of a country's plan row; null clears one. The rest of the
   *  month stays. */
  saveGoal(month: string, country: string, body: Partial<Record<PlanCell, number | null>> & { sFmt?: PlanFormat | null }): Observable<{ updatedAt: string }> {
    return this.api.patch<{ updatedAt: string }>(
      `/influence/plans/${encodeURIComponent(month)}/rows/${encodeURIComponent(country)}`, body);
  }

  /** Takes a country out of the month's plan (the table's ×). */
  deleteGoal(month: string, country: string): Observable<{ updatedAt: string }> {
    return this.api.delete<{ updatedAt: string }>(
      `/influence/plans/${encodeURIComponent(month)}/rows/${encodeURIComponent(country)}`);
  }

  /** Stores the order of the month's countries (the table's ▲ ▼). */
  setGoalOrder(month: string, order: string[]): Observable<{ updatedAt: string }> {
    return this.api.put<{ updatedAt: string }>(`/influence/plans/${encodeURIComponent(month)}/order`, { order });
  }

  /** The «Рекомендації Claude» block: a card per country with a goal of
   *  views or a budget in the month's plan. */
  adRecommend(month: string, country?: string): Observable<{ month: string; countries: Recommendation[] }> {
    return this.api.get<{ month: string; countries: Recommendation[] }>('/influence/ads/recommend', country ? { month, country } : { month });
  }

  /** The «Динаміка» block: one country's published ads by month over the
   *  twelve months ending at `month`. `country` is the screen's filter;
   *  without it the server takes `prefer` if it has data, else the first. */
  adDynamics(month: string, country?: string, prefer?: string): Observable<AdDynamics> {
    const q: Record<string, string> = { month };
    if (country) q['country'] = country;
    if (prefer) q['prefer'] = prefer;
    return this.api.get<AdDynamics>('/influence/ads/dynamics', q);
  }

  /** Months that have an ad or a plan, newest first — the period picker's past. */
  adMonths(): Observable<{ months: string[] }> {
    return this.api.get<{ months: string[] }>('/influence/ads/months');
  }

  /** «Реклама за країнами» under the plan: the plan's countries with the
   *  bloggers of the period (GET /influence/ads/by-country). */
  adPlanCountries(month: string): Observable<PlanAdsAnswer> {
    return this.api.get<PlanAdsAnswer>('/influence/ads/by-country', { month });
  }

  /** «Реферальні виплати»: the referral ads of every month, the nearest
   *  deadline first; only the country narrows them. */
  adReferrals(country?: string): Observable<AdReferrals> {
    return this.api.get<AdReferrals>('/influence/ads/referrals', country ? { country } : {});
  }

  /** «+ Додати блогера» under a country: an ad for the handle, the card
   *  made first when `create` is set (404 unknown_blogger otherwise). */
  quickAd(body: { handle: string; country: string; month: string; create?: boolean }): Observable<{ ad: Ad; blogger: Blogger; created: boolean }> {
    return this.api.post<{ ad: Ad; blogger: Blogger; created: boolean }>('/influence/ads/quick', body);
  }

  createAd(body: Partial<Ad> & AdPackageReq & { bloggerId: string }): Observable<Ad> {
    return this.api.post<Ad>('/influence/ads', body);
  }

  saveAd(id: string, body: Record<string, unknown>): Observable<Ad> {
    return this.api.put<Ad>(`/influence/ads/${encodeURIComponent(id)}`, body);
  }

  cancelAd(id: string): Observable<void> {
    return this.api.delete<void>(`/influence/ads/${encodeURIComponent(id)}`);
  }

  /** One more ad in the package of the ad named, waiting for a decision. */
  addExtraAd(id: string): Observable<Ad> {
    return this.api.post<Ad>(`/influence/ads/${encodeURIComponent(id)}/extra`, {});
  }

  /** Confirm or reject an extra ad; the server divides the price again. */
  decideExtraAd(id: string, ok: boolean): Observable<{ ad: Ad; package: AdPackage; share?: number }> {
    return this.api.post(`/influence/ads/${encodeURIComponent(id)}/decide`, { ok });
  }

  /** «Вирішено» on the wrong-page flag. */
  resolveAdPage(id: string): Observable<Ad> {
    return this.api.post<Ad>(`/influence/ads/${encodeURIComponent(id)}/page-ok`, {});
  }

  romi(blogger: string, from?: string, to?: string): Observable<Romi> {
    const params: Record<string, string> = { blogger };
    if (from) params['from'] = from;
    if (to) params['to'] = to;
    return this.api.get<Romi>('/influence/romi', params);
  }

  listCountries(): Observable<Country[]> {
    return this.api.get<{ countries: Country[] }>('/influence/countries').pipe(
      map((r) => (Array.isArray(r?.countries) ? r.countries : [])),
    );
  }

  getCountryCard(code: string): Observable<CountryCard> {
    return this.api.get<CountryCard>(`/influence/countries/${encodeURIComponent(code)}/card`);
  }

  saveCountry(code: string, body: Partial<Country>): Observable<Country> {
    return this.api.put<Country>(`/influence/countries/${encodeURIComponent(code)}`, body);
  }

  getPlan(month: string): Observable<Plan> {
    return this.api.get<Plan>(`/influence/plans/${encodeURIComponent(month)}`);
  }

  savePlan(month: string, body: Partial<Plan>): Observable<Plan> {
    return this.api.put<Plan>(`/influence/plans/${encodeURIComponent(month)}`, body);
  }

  /** What the transfer file would do (preview) and doing it (commit). The
   *  file is sent twice on purpose: the commit re-plans against the data as
   *  it is now, so what was approved is what runs. `before` is the section
   *  of the same export a preview depends on and that isn't stored yet. */
  transfer(entity: TransferEntity, file: File, commit: boolean,
           before?: { entity: TransferEntity; file: File }): Observable<TransferPlan> {
    const form = new FormData();
    form.append('entity', entity);
    form.append('file', file);
    if (before) form.append(before.entity, before.file);
    return this.api.postForm<TransferPlan>(`/influence/transfer/${commit ? 'commit' : 'preview'}`, form);
  }
}
