import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import './Tooltip.css'

const GAP = 8
const EDGE = 8
// The pointer may cross the gap onto the tooltip (to read it under a
// magnifier, WCAG 1.4.13) without it closing; opening has no delay.
const HIDE_DELAY_MS = 120

export interface TooltipPlacement {
  top: number
  left: number
  side: 'above' | 'below'
}

// placeTooltip puts the tooltip centred above its trigger, below when the top
// of the window has no room for it, and keeps it inside the window sideways.
export function placeTooltip(
  trigger: { top: number; bottom: number; left: number; width: number },
  tooltip: { width: number; height: number },
  viewport: { width: number; height: number },
): TooltipPlacement {
  const aboveTop = trigger.top - GAP - tooltip.height
  const fitsAbove = aboveTop >= EDGE
  const fitsBelow = trigger.bottom + GAP + tooltip.height <= viewport.height - EDGE
  const side = fitsAbove || !fitsBelow ? 'above' : 'below'
  const centred = trigger.left + trigger.width / 2 - tooltip.width / 2
  const left = Math.max(EDGE, Math.min(centred, viewport.width - EDGE - tooltip.width))
  return { top: side === 'above' ? aboveTop : trigger.bottom + GAP, left, side }
}

// Tooltip shows its content the moment the pointer is over (or focus is on)
// its children, in the app's own style for each interface (.app-tooltip in
// glass.css and ui2/primitives.css), never the browser's title tooltip. It is
// a manual popover, so it renders in the top layer: a scrolling table or a
// glass panel cannot clip it. Escape, scrolling or leaving closes it.
//
// The content is extra: the trigger must already carry the same information
// for assistive technology (an aria-label), so the tooltip is aria-hidden and
// a screen reader does not read it twice.
export function Tooltip({ content, children }: { content: ReactNode; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const triggerRef = useRef<HTMLSpanElement>(null)
  const tooltipRef = useRef<HTMLSpanElement>(null)
  const hideTimer = useRef<number | undefined>(undefined)

  const show = () => {
    window.clearTimeout(hideTimer.current)
    setOpen(true)
  }
  const hideSoon = () => {
    window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => setOpen(false), HIDE_DELAY_MS)
  }

  useLayoutEffect(() => {
    const tooltip = tooltipRef.current
    const trigger = triggerRef.current
    if (!open || !tooltip || !trigger) return
    // The top layer, where the browser supports popovers; elsewhere it stays
    // a fixed-position box.
    if (typeof tooltip.showPopover === 'function') tooltip.showPopover()
    const box = tooltip.getBoundingClientRect()
    const placement = placeTooltip(trigger.getBoundingClientRect(), box, { width: window.innerWidth, height: window.innerHeight })
    tooltip.style.top = `${placement.top}px`
    tooltip.style.left = `${placement.left}px`
    tooltip.dataset.side = placement.side

    const close = () => setOpen(false)
    const closeOnEscape = (e: KeyboardEvent) => { if (e.key === 'Escape') close() }
    window.addEventListener('scroll', close, true)
    window.addEventListener('resize', close)
    document.addEventListener('keydown', closeOnEscape)
    return () => {
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('resize', close)
      document.removeEventListener('keydown', closeOnEscape)
    }
  }, [open])

  useEffect(() => () => window.clearTimeout(hideTimer.current), [])

  return (
    <span ref={triggerRef} className="app-tooltip-trigger" data-tooltip-open={open || undefined}
      onPointerEnter={show} onPointerLeave={hideSoon} onFocus={show} onBlur={() => setOpen(false)}>
      {children}
      {open && (
        // Inside the trigger in the DOM, so moving onto the tooltip is not
        // leaving the trigger and it stays open while being read.
        <span ref={tooltipRef} aria-hidden="true" className="app-tooltip"
          {...({ popover: 'manual' } as object)}>
          {content}
        </span>
      )}
    </span>
  )
}
