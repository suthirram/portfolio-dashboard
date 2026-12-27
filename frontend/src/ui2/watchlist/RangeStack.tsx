import type { RangeLines } from './watchlistFormat'

// RangeStack shows a high / low range on two rows (high above low) so the
// column stays narrow and the table fits the window. Inline styles keep it
// identical in both interfaces.
export function RangeStack({ range }: { range: RangeLines }) {
  return (
    <>
      <span style={{ display: 'block' }}><span style={{ opacity: 0.6, fontSize: 10 }}>H </span>{range.high}</span>
      <span style={{ display: 'block' }}><span style={{ opacity: 0.6, fontSize: 10 }}>L </span>{range.low}</span>
    </>
  )
}
