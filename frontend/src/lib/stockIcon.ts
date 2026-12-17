// Derives a consistent, visually distinct color pair from the ticker symbol.
// Used by StockIcon, the holding tile in both UIs (DD-020 §6.1).
export function stockIconStyle(symbol: string): { background: string; color: string } {
  const ticker = (symbol ?? '').split('.')[0]
  let hash = 0
  for (const char of ticker.toUpperCase()) hash = (hash * 31 + char.charCodeAt(0)) % 360
  return { background: `hsl(${hash},55%,92%)`, color: `hsl(${hash},60%,38%)` }
}

// stockIconLetters is the tile's fallback text: up to four letters of the
// ticker (JPL.NS → JPL).
export function stockIconLetters(symbol: string): string {
  return (symbol ?? '').split('.')[0].slice(0, 4)
}
