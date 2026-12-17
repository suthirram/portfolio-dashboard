import { useState } from 'react'
import { mediaUrl } from '../lib/api/client'
import { useLogo } from '../lib/logos/LogoMapContext'
import { stockIconLetters, stockIconStyle } from '../lib/stockIcon'
import './StockIcon.css'

// StockIcon is a holding's tile in both UIs (DD-020 §6.1): the company logo
// when the viewer's map has one they may see, else the ticker letters.
export function StockIcon({ symbol }: { symbol: string }) {
  return <StockTile symbol={symbol} mediaId={useLogo(symbol)?.media_id} />
}

// StockTile renders mediaId's image, or symbol's letters when there is none
// or the image fails to load. The Logos page uses it directly, since a
// company's logo there comes from the company, not the viewer's map.
export function StockTile({ symbol, mediaId }: { symbol: string; mediaId?: string }) {
  const [failedId, setFailedId] = useState<string | null>(null)
  if (mediaId && mediaId !== failedId) {
    return (
      <div className="stock-icon u2-stock-icon stock-icon-logo" aria-hidden="true">
        <img src={mediaUrl(mediaId)} alt="" onError={() => setFailedId(mediaId)} />
      </div>
    )
  }
  return (
    <div className="stock-icon u2-stock-icon" style={stockIconStyle(symbol)} aria-hidden="true">
      {stockIconLetters(symbol)}
    </div>
  )
}
