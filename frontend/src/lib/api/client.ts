import type { components } from './schema.gen'
import type {
  ForexRate,
  Holding,
  HoldingInput,
  HoldingClassificationInput,
  ProfileLookup,
  HoldingWithPrice,
  MarketPrice,
  PricesResponse,
  StockXirrView,
  Summary,
  Transaction,
  TransactionInput,
  TransactionWithHolding,
  DividendCurrency,
  DividendImportInput,
  DividendImportPreview,
  DividendImportResult,
  DividendView,
  TradeImportInput,
  TradeImportPreview,
  TradeImportResult,
  WatchlistHistory,
  WatchlistItem,
  WatchlistList,
} from '../../types'
import {
  dividendsPath,
  classificationPath,
  holdingPath,
  holdingTransactionsPath,
  holdingsPath,
  pricesPath,
  summaryPath,
  transactionPath,
  xirrPath,
  transactionsPath,
} from '../../features/admin/actAsRouting'

type Schemas = components['schemas']
export type Region = Schemas['Region']
export type SecurityQuestion = Schemas['SecurityQuestion']
export type SecurityAnswerInput = Schemas['SecurityAnswerInput']
export type User = Schemas['User']
export type SignupRequest = Schemas['SignupRequest']
export type LoginRequest = Schemas['LoginRequest']
export type RecoverRequest = Schemas['RecoverRequest']
export type RecoverQuestionsRequest = Schemas['RecoverQuestionsRequest']
export type ChangePasswordRequest = Schemas['ChangePasswordRequest']
export type UpdateProfileRequest = Schemas['UpdateProfileRequest']
export type UpdateSecurityQuestionsRequest = Schemas['UpdateSecurityQuestionsRequest']
export type OnboardingRequest = Schemas['OnboardingRequest']
export type RegionUpdateRequest = Schemas['RegionUpdateRequest']
export type GoldToggleRequest = Schemas['GoldToggleRequest']
export type PremiumToggleRequest = Schemas['PremiumToggleRequest']
export type UserFlagToggleRequest = Schemas['UserFlagToggleRequest']
export type UiModeRequest = Schemas['UiModeRequest']
export type InvestmentDelta = Schemas['InvestmentDelta']
export type BrandingFont = Schemas['BrandingFont']
export type BrandingSettings = Schemas['BrandingSettings']
export type BrandingUpdateRequest = Schemas['BrandingUpdateRequest']
export type GoldTransaction = Schemas['GoldTransaction']
export type GoldTransactionInput = Schemas['GoldTransactionInput']
export type GoldPrice = Schemas['GoldPrice']
export type GoldMetrics = Schemas['GoldMetrics']
export type OverallPoint = Schemas['OverallPoint']
export type OverallHistory = Schemas['OverallHistory']
export type FxDates = Schemas['FxDates']
export type RecapResponse = Schemas['RecapResponse']
export type CurrencyRecap = Schemas['CurrencyRecap']
export type LogoEntry = Schemas['LogoEntry']
export type LogoListResponse = Schemas['LogoListResponse']
export type LogoState = Schemas['LogoState']
export type LogoCompany = Schemas['LogoCompany']
export type LogoNewSymbol = Schemas['LogoNewSymbol']

const BASE = import.meta.env.VITE_API_URL
  ? `${import.meta.env.VITE_API_URL}/api`
  : '/api'

// CSRF: with SameSite=None cookies we require a custom header on every
// state-changing request. A cross-origin form can't add it without a
// preflight, which the explicit-origin CORS config denies (DD-001 §5).
const CSRF_HEADER = 'X-Requested-With'
const CSRF_VALUE = 'portfolio-dashboard'

export class ApiError extends Error {
  // body is the parsed JSON error payload, when there was one (e.g. the
  // dividend import's 422 preview).
  constructor(public status: number, message: string, public body?: unknown) {
    super(message)
  }
}

// The auth provider listens here for a 401, the answer every endpoint gives
// once the session has ended. A wrong current password is a 401 too, so the
// listener confirms with /auth/me, whose own 401 is not reported.
let unauthorizedListener: (() => void) | null = null

export function onUnauthorized(listener: () => void): () => void {
  unauthorizedListener = listener
  return () => { if (unauthorizedListener === listener) unauthorizedListener = null }
}

// request sends JSON, or a FormData body as multipart (logo uploads): the
// browser then sets the multipart Content-Type with its boundary.
async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const multipart = body instanceof FormData
  const headers: Record<string, string> = multipart ? {} : { 'Content-Type': 'application/json' }
  if (method !== 'GET' && method !== 'HEAD') headers[CSRF_HEADER] = CSRF_VALUE
  const opts: RequestInit = { method, headers, credentials: 'include' }
  if (body !== undefined) opts.body = multipart ? body : JSON.stringify(body)
  const response = await fetch(`${BASE}${path}`, opts)
  if (response.status === 401 && path !== '/auth/me') unauthorizedListener?.()
  return parseResponse<T>(response)
}

// parseResponse decodes a JSON body and turns a non-2xx status into an
// ApiError carrying the server's {"error": "..."} message.
async function parseResponse<T>(res: Response): Promise<T> {
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      // Non-JSON body (e.g. an HTML error page from an upstream proxy);
      // fall through and surface the raw text via the HTTP status below.
    }
  }

  if (!res.ok) {
    const msg =
      (data && typeof data === 'object' && 'error' in data && typeof (data as { error: unknown }).error === 'string')
        ? (data as { error: string }).error
        : text || `HTTP ${res.status}`
    throw new ApiError(res.status, msg, data ?? undefined)
  }

  return data as T
}

interface DeleteResponse {
  message?: string
}

export const api = {
  // Auth — public.
  getRegions:           () => request<Region[]>('GET', '/regions'),
  getQuestions:         () => request<SecurityQuestion[]>('GET', '/auth/security-questions'),
  signup:               (body: SignupRequest) => request<User>('POST', '/auth/signup', body),
  login:                (body: LoginRequest)  => request<User>('POST', '/auth/login', body),
  recoverQuestions:     (body: RecoverQuestionsRequest) => request<SecurityQuestion[]>('POST', '/auth/recover/questions', body),
  recoverPassword:      (body: RecoverRequest)  => request<void>('POST', '/auth/recover', body),
  getBranding:          () => request<BrandingSettings>('GET', '/branding'),

  // Auth — session.
  me:                   () => request<User>('GET', '/auth/me'),
  logout:               () => request<void>('POST', '/auth/logout'),
  updatePassword:       (body: ChangePasswordRequest) => request<void>('PUT', '/auth/password', body),
  updateProfile:        (body: UpdateProfileRequest)  => request<User>('PUT', '/auth/profile', body),
  updateSecurityQs:     (body: UpdateSecurityQuestionsRequest) => request<void>('PUT', '/auth/security-questions/answers', body),
  completeOnboarding:   (body: OnboardingRequest) => request<User>('POST', '/auth/onboarding', body),

  // Holdings CRUD (own portfolio when userId is undefined; act-as when set).
  // Path mapping lives in features/admin/actAsRouting.ts.
  listHoldings:   (userId?: string) =>
    request<Holding[]>('GET', holdingsPath(userId)),
  createHolding:  (body: HoldingInput, userId?: string) =>
    request<Holding>('POST', holdingsPath(userId), body),
  updateHolding:  (id: string, body: HoldingInput, userId?: string) =>
    request<Holding>('PUT', holdingPath(id, userId), body),
  deleteHolding:  (id: string, userId?: string) =>
    request<DeleteResponse>('DELETE', holdingPath(id, userId)),
  confirmClassification: (id: string, body: HoldingClassificationInput, userId?: string) =>
    request<Holding>('PUT', classificationPath(id, userId), body),
  getPrices:      (userId?: string) =>
    request<PricesResponse>('GET', pricesPath(userId)),
  getSummary:     (userId?: string) =>
    request<Summary>('GET', summaryPath(userId)),
  getStockXirr:   (userId?: string) =>
    request<StockXirrView>('GET', xirrPath(userId)),

  // Transactions — per-holding ledger. The holding's position is recomputed
  // server-side after every write, so callers should refresh holdings/prices.
  listTransactions:   (holdingId: string, userId?: string) =>
    request<Transaction[]>('GET', holdingTransactionsPath(holdingId, userId)),
  createTransaction:  (holdingId: string, body: TransactionInput, userId?: string) =>
    request<Transaction>('POST', holdingTransactionsPath(holdingId, userId), body),
  updateTransaction:  (id: string, body: TransactionInput, userId?: string) =>
    request<Transaction>('PUT', transactionPath(id, userId), body),
  deleteTransaction:  (id: string, userId?: string) =>
    request<DeleteResponse>('DELETE', transactionPath(id, userId)),

  // Portfolio-wide ledger (PD-047). Same act-as shape as listHoldings: the
  // path mapping lives in actAsRouting, so the view never builds it inline.
  listAllTransactions: (userId?: string) =>
    request<TransactionWithHolding[]>('GET', transactionsPath(userId)),
  // Trades CSV import (PD-051): preview, then an atomic commit.
  previewTradeImport: (body: TradeImportInput, userId?: string) =>
    request<TradeImportPreview>('POST', `${transactionsPath(userId)}/import/preview`, body),
  importTrades: (body: TradeImportInput, userId?: string) =>
    request<TradeImportResult>('POST', `${transactionsPath(userId)}/import`, body),
  // The Transactions page's investment delta from the ledger (PD-052).
  getInvestmentDelta: (year: number) => request<InvestmentDelta>('GET', `/transactions/investment-delta?year=${year}`),

  // Dividends (PD-048): one currency tab, CSV import, delete-all. Single
  // dividends are written through the ledger methods above.
  listDividends: (currency: DividendCurrency, userId?: string) =>
    request<DividendView>('GET', `${dividendsPath(userId)}?currency=${currency}`),
  previewDividendImport: (body: DividendImportInput, userId?: string) =>
    request<DividendImportPreview>('POST', `${dividendsPath(userId)}/import/preview`, body),
  importDividends: (body: DividendImportInput, userId?: string) =>
    request<DividendImportResult>('POST', `${dividendsPath(userId)}/import`, body),
  deleteAllDividends: (currency: DividendCurrency, userId?: string) =>
    request<{ deleted: number }>('DELETE', `${dividendsPath(userId)}?currency=${currency}`),

  // Market.
  getMarketProfile: (symbol: string) => request<ProfileLookup>('GET', `/market/profile?symbol=${encodeURIComponent(symbol)}`),
  getMarketPrice: (symbol: string) => request<MarketPrice>('GET', `/market/price?symbol=${encodeURIComponent(symbol)}`),
  // Watchlist (PRD-021): the caller's private list; history only for watched symbols.
  getWatchlist:           () => request<WatchlistList>('GET', '/watchlist'),
  addWatchlistSymbol:     (symbol: string) => request<WatchlistItem>('POST', '/watchlist', { symbol }),
  removeWatchlistSymbol:  (symbol: string) => request<DeleteResponse>('DELETE', `/watchlist/${encodeURIComponent(symbol)}`),
  getWatchlistHistory:    (symbol: string) => request<WatchlistHistory>('GET', `/watchlist/${encodeURIComponent(symbol)}/history`),
  getForexRate:   (from = 'INR', to = 'EUR') => request<ForexRate>('GET', `/market/forex?from=${from}&to=${to}`),

  // History (PR6 — plain Echo routes, not yet in OpenAPI; types inlined below).
  // includePrevious also returns the latest row before `from` (PRD-006 §4).
  listHistory:        (from: string, to: string, includePrevious = false) =>
    request<HistoryList>('GET', `/history?from=${from}&to=${to}${includePrevious ? '&include_previous=true' : ''}`),
  getOverallHistory:  (from: string, to: string) =>
    request<OverallHistory>('GET', `/history/overall?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`),
  addHistoryRow:      (body: AddHistoryRowInput) => request<HistoryRow>('POST', '/history', body),
  patchHistoryRegions:(date: string, body: PatchHistoryRegionsInput) => request<HistoryRow>('PUT', `/history/${date}/regions`, body),
  deleteHistoryRow:   (date: string) => request<void>('DELETE', `/history/${date}`),
  pasteHistory:       (body: PasteHistoryInput) => request<PasteHistoryReport>('POST', '/history/paste', body),
  getFxMissing:       () => request<FxDates>('GET', '/history/fx-missing'),
  refetchFx:          (dates: string[]) => request<FxDates>('POST', '/history/fx-refetch', { dates }),

  // Admin.
  adminListUsers:       (includeHidden = false) => request<User[]>('GET', `/admin/users${includeHidden ? '?include_hidden=1' : ''}`),
  adminGetUser:         (id: string) => request<User>('GET', `/admin/users/${id}`),
  adminDeleteUser:      (id: string) => request<DeleteResponse>('DELETE', `/admin/users/${id}`),
  adminResetLockout:    (id: string) => request<void>('POST', `/admin/users/${id}/reset-lockout`, {}),
  adminHideUser:        (id: string) => request<void>('POST', `/admin/users/${id}/hide`, {}),
  adminReactivateUser:  (id: string) => request<void>('POST', `/admin/users/${id}/reactivate`, {}),
  adminPromoteUser:     (id: string) => request<User>('POST', `/admin/users/${id}/promote`, {}),
  adminDemoteUser:      (id: string) => request<User>('POST', `/admin/users/${id}/demote`, {}),
  adminSetUserRegion:   (id: string, body: RegionUpdateRequest) => request<User>('PUT', `/admin/users/${id}/region`, body),
  adminSetUserGold:     (id: string, body: GoldToggleRequest) => request<void>('PUT', `/admin/users/${id}/gold`, body),
  adminSetUserPremium:  (id: string, body: PremiumToggleRequest) => request<void>('PUT', `/admin/users/${id}/premium`, body),
  adminSetUserDeltaFromHistory: (id: string, body: UserFlagToggleRequest) =>
    request<void>('PUT', `/admin/users/${id}/delta-from-history`, body),
  adminSetUserUiRevamp: (id: string, body: UserFlagToggleRequest) =>
    request<void>('PUT', `/admin/users/${id}/ui-revamp`, body),
  adminSetUserUiMode:   (id: string, body: UiModeRequest) =>
    request<void>('PUT', `/admin/users/${id}/ui-mode`, body),
  adminUpdateBranding:  (body: BrandingUpdateRequest) => request<BrandingSettings>('PUT', '/admin/branding', body),

  // Company logos (DD-020). One resource; the backend decides by role and state.
  listLogoTab:          (state: LogoState) => request<LogoListResponse>('GET', `/logos?state=${state}`),
  putLogo:              (symbol: string, form: FormData) => request<LogoEntry>('PUT', `/logos/${encodeURIComponent(symbol)}`, form),
  // expect is the state the admin saw; the server refuses (409) when the
  // company has moved on, so a stale view can't step it down twice.
  deleteLogo:           (symbol: string, expect?: LogoState) =>
    request<LogoEntry>('DELETE', `/logos/${encodeURIComponent(symbol)}${expect ? `?expect=${expect}` : ''}`),

  listGoldTransactions:  () => request<GoldTransaction[]>('GET', '/gold/transactions'),
  createGoldTransaction: (body: GoldTransactionInput) => request<GoldTransaction>('POST', '/gold/transactions', body),
  updateGoldTransaction: (id: number, body: GoldTransactionInput) => request<GoldTransaction>('PUT', `/gold/transactions/${id}`, body),
  deleteGoldTransaction: (id: number) => request<void>('DELETE', `/gold/transactions/${id}`),
  listGoldPrices:        (from?: string, to?: string) => {
    const query = new URLSearchParams()
    if (from) query.set('from', from)
    if (to) query.set('to', to)
    const qs = query.toString()
    return request<GoldPrice[]>('GET', `/gold/prices${qs ? `?${qs}` : ''}`)
  },
  putGoldPrices:         (prices: GoldPrice[]) => request<void>('PUT', '/gold/prices', prices),
  listGoldMissingDates:  () => request<{ missing: string[] }>('GET', '/gold/missing-dates'),
  getGoldMetrics:        () => request<GoldMetrics>('GET', '/gold/metrics'),
  adminListAdmins:      () => request<User[]>('GET', '/admin/admins'),

  // Year in Review (PD-062).
  getRecap: (year: number, userId?: string) =>
    request<RecapResponse>('GET', `/recap/${year}${userId ? `?userId=${userId}` : ''}`),
}

// getLogoMap revalidates the viewer's logo map (DD-020 §3.1). Resolves to
// null on 304 so the caller keeps its cached map.
export async function getLogoMap(etag: string | null): Promise<{ logos: Record<string, LogoEntry>; etag: string | null } | null> {
  const headers: Record<string, string> = {}
  if (etag) headers['If-None-Match'] = etag
  const res = await fetch(`${BASE}/logos`, { headers, credentials: 'include' })
  if (res.status === 304) return null
  if (!res.ok) throw new ApiError(res.status, `HTTP ${res.status}`)
  const body = await res.json() as LogoListResponse
  return { logos: body.logos ?? {}, etag: res.headers.get('ETag') }
}

// getLogos reads the viewer's entries for symbols they may not hold (an
// admin's act-as views). The server applies the viewer's own visibility.
export async function getLogos(symbols: string[]): Promise<Record<string, LogoEntry>> {
  const body = await request<LogoListResponse>('GET', `/logos?symbols=${encodeURIComponent(symbols.join(','))}`)
  return body.logos ?? {}
}

// mediaUrl is where an image id is served (cached forever; ADR-0005).
export const mediaUrl = (mediaId: string) => `${BASE}/media/${encodeURIComponent(mediaId)}`

// ---- History types ----
// Shape mirrors backend/internal/services/history.go. When the strict-server migration in PD-042 §3.6 happens, replace these with
// Schemas['HistoryRow'] etc.

export type SnapshotSource = 'cron' | 'manual'

export interface RegionSnapshot {
  invested: number
  current: number
  source: SnapshotSource
}

export interface HistoryTotals {
  invested_total: number
  current_total: number
  pnl_pct: number | null
}

export interface HistoryHolding {
  symbol: string
  script: string
  currency: string
  quantity: number
  close_price: number
  price_date?: string
  current?: number
  // Dividends from this stock on or before the row date (PRD-005 §9).
  dividends?: number
}

// Dividends per currency as of a History row (PRD-005 §9), computed on read.
export interface DividendHistoryOverlay {
  to_date: number
  on_day: number
}

// Physical-gold overlay on a history row (PRD-003 §8); present only for
// gold-enabled users on dates on/after their first purchase with a price.
export interface GoldHistoryOverlay {
  invested: number
  current: number
  volatility_pct: number
  pnl_pct: number | null
}

export interface HistoryRow {
  date: string
  regions: Record<string, RegionSnapshot>
  totals: HistoryTotals
  // Per-stock breakdown for cron rows; absent on manual-only rows.
  holdings?: HistoryHolding[]
  // Gold position as-of the row date; absent for non-gold users / pre-purchase rows.
  gold?: GoldHistoryOverlay
  // Dividends to date per currency; absent before the first dividend.
  dividends?: Record<string, DividendHistoryOverlay>
  // Frontend-only: a synthetic row built client-side from live prices for
  // "today" when no snapshot exists yet (see historyShared.buildLiveRow).
  // Never sent to or returned by the backend.
  tentative?: boolean
}

export interface HistoryList {
  currency: string
  rows: HistoryRow[]
}

export interface AddHistoryRowInput {
  date: string
  regions: Record<string, Omit<RegionSnapshot, 'source'>>
}

export interface PatchHistoryRegionsInput {
  regions: Record<string, Omit<RegionSnapshot, 'source'>>
}

export interface PasteHistoryInput {
  month: string
  rows: AddHistoryRowInput[]
}

export interface DateConflict {
  date: string
  existing: Record<string, RegionSnapshot>
  incoming: Record<string, Omit<RegionSnapshot, 'source'>>
}

export interface RejectedPasteRow {
  date: string
  reason: string
}

export interface PasteHistoryReport {
  applied: string[]
  conflicts: DateConflict[]
  rejected: RejectedPasteRow[]
}

// Helper re-exports for callers that want price-enriched holdings.
export type { HoldingWithPrice }
