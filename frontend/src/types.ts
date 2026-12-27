// Public API types. Sourced from generated OpenAPI schema (schema.gen.ts) —
// regenerate via `npm run gen:api` whenever any file under backend/api/specs/ changes.

import type { components, operations } from './lib/api/schema.gen'

type Schemas = components['schemas']

export type Holding = Schemas['Holding']
export type HoldingInput = Schemas['HoldingInput']
export type HoldingClassification = Schemas['HoldingClassification']
export type HoldingClassificationInput = Schemas['HoldingClassificationInput']
export type ProfileLookup = Schemas['ProfileLookup']
export type HoldingWithPrice = Schemas['HoldingWithPrice']
export type PricesResponse = Schemas['PricesResponse']
export type Summary = Schemas['Summary']
export type CurrencyChange = Schemas['CurrencyChange']
export type Transaction = Schemas['Transaction']
export type TransactionInput = Schemas['TransactionInput']
export type TransactionLeg = Schemas['TransactionLeg']
export type TransactionWithHolding = Schemas['TransactionWithHolding']
export type DividendView = Schemas['DividendView']
export type DividendRow = Schemas['DividendRow']
export type DividendImportRow = Schemas['DividendImportRow']
export type DividendImportInput = Schemas['DividendImportInput']
export type DividendImportPreview = Schemas['DividendImportPreview']
export type DividendImportResult = Schemas['DividendImportResult']
export type DividendNameResolution = Schemas['DividendNameResolution']
export type DividendCurrency = DividendImportInput['currency']
export type TradeImportRow = Schemas['TradeImportRow']
export type TradeImportInput = Schemas['TradeImportInput']
export type TradeImportPreview = Schemas['TradeImportPreview']
export type TradeImportResult = Schemas['TradeImportResult']
export type StockXirrView = Schemas['StockXirrView']
export type StockXirrHolding = Schemas['StockXirrHolding']
export type StockXirrCurrency = Schemas['StockXirrCurrency']
export type WatchlistItem = Schemas['WatchlistItem']
export type WatchlistList = Schemas['WatchlistList']
export type WatchlistHistory = Schemas['WatchlistHistory']
export type WatchlistHistoryPoint = Schemas['WatchlistHistoryPoint']

export type Exchange = NonNullable<Holding['exchange']>
export type HoldingType = NonNullable<Holding['type']>
export type Currency = NonNullable<Holding['currency']>
export type TransactionType = NonNullable<Transaction['type']>

// MarketPrice / ForexRate are declared inline in the spec; extract from
// the generated operations type rather than redefining by hand.
export type MarketPrice = operations['getMarketPrice']['responses'][200]['content']['application/json']
export type ForexRate = operations['getForexRate']['responses'][200]['content']['application/json']
