import { useState } from 'react'
import { mediaUrl } from '../lib/api/client'
import { useLogo } from '../lib/logos/LogoMapContext'
import { stockIconLetters, stockIconStyle } from '../lib/stockIcon'
import './StockIcon.css'

// StockIcon is a holding's tile in both UIs (DD-020 §6.1): the company logo
// when the viewer's map has one they may see, else the ticker letters.
export function StockIcon({ symbol }: { symbol: string }) {
  const entry = useLogo(symbol)
  const [failedId, setFailedId] = useState<string | null>(null)
  const mediaId = entry?.media_id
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
