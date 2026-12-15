import { useEffect, useState } from 'react'

const COUNTABLE = /^([₹€$+-]*)(\d[\d,]*(?:\.\d+)?)(K|k|L| Cr|M|B|%)?$/
const DURATION_MS = 900

interface Parsed {
  prefix: string
  target: number
  decimals: number
  grouped: boolean
  suffix: string
}

function parse(value: string): Parsed | null {
  const match = COUNTABLE.exec(value)
  if (!match) return null
  const [, prefix, digits, suffix = ''] = match
  const decimalPart = digits.split('.')[1]
  return {
    prefix,
    target: Number(digits.replace(/,/g, '')),
    decimals: decimalPart ? decimalPart.length : 0,
    grouped: digits.includes(','),
    suffix,
  }
}

function render(parsed: Parsed, current: number): string {
  const body = parsed.grouped
    ? current.toLocaleString('en-US', { maximumFractionDigits: parsed.decimals, minimumFractionDigits: parsed.decimals })
    : current.toFixed(parsed.decimals)
  return `${parsed.prefix}${body}${parsed.suffix}`
}

function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
}

// Counts a formatted amount ("₹85.0K", "15.2%", "€1.25M") up from zero each
// time the card becomes active; non-numeric values render unchanged.
export default function AnimatedValue({ value, active }: { value: string; active: boolean }) {
  const parsed = parse(value)
  const [shown, setShown] = useState(value)

  useEffect(() => {
    if (!parsed || !active || prefersReducedMotion()) {
      setShown(value)
      return
    }
    let frame = 0
    const start = performance.now()
    const tick = (now: number) => {
      const progress = Math.min(1, (now - start) / DURATION_MS)
      const eased = 1 - Math.pow(2, -10 * progress)
      setShown(progress < 1 ? render(parsed, parsed.target * eased) : value)
      if (progress < 1) frame = requestAnimationFrame(tick)
    }
    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [value, active])

  return <>{shown}</>
}
