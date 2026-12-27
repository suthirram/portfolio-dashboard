import { api, ApiError } from './api/client'

// QuoteTest is the outcome of the symbol Test button: a usable quote, or the
// message to show the user.
export interface QuoteTest {
  price?: number
  currency?: string
  error?: string
}

// testSymbolQuote asks the backend for a live quote so the user sees whether a
// ticker resolves before saving it. Shared by the holding form and the
// watchlist form so both give the same verdict and the same wording.
export async function testSymbolQuote(symbol: string): Promise<QuoteTest> {
  try {
    const data = await api.getMarketPrice(symbol)
    return data.price != null && Number.isFinite(data.price) && data.price > 0
      ? data
      : { error: 'No valid quote found for this symbol.' }
  } catch (error) {
    return {
      error: error instanceof ApiError
        ? "Couldn't get a quote for this symbol. Check it (for example TCS.NS) and try again."
        : "Couldn't reach the server. Check your connection and try again.",
    }
  }
}
