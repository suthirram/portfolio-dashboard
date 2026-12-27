import { useRef, useState } from 'react'
import type { ThemeName } from '../lib/useTheme'
import { useLightDismiss } from '../lib/useLightDismiss'

// ThemePicker: direct one-click theme selection (no cycling). Rendered
// inside the dashboard's user menu. Page headers use the inline variant,
// which shows the current theme first and opens the options on click. The
// Cyber option appears only for premium accounts. The inline root carries
// .theme-picker-inline so the glass shell (PD-054), which has its own
// picker, can hide the page header's copy.

// icon and name are the label's two parts, kept apart so a narrow header can
// show the inline trigger as the icon alone (.theme-picker-name hides).
const OPTIONS: { id: ThemeName; label: string; icon: string; name: string; premiumOnly?: boolean }[] = [
  { id: 'cyberpunk', label: '⚡ Cyber', icon: '⚡', name: 'Cyber', premiumOnly: true },
  { id: 'light', label: '☀ Light', icon: '☀', name: 'Light' },
  { id: 'dark', label: '🌙 Dark', icon: '🌙', name: 'Dark' },
]

export default function ThemePicker({ theme, premium, onSelect, variant = 'menu' }: {
  theme: ThemeName
  premium?: boolean
  onSelect: (theme: ThemeName) => void
  /** 'menu' = direct choices inside a dropdown; 'inline' = compact page-header dropdown. */
  variant?: 'menu' | 'inline'
}) {
  const [open, setOpen] = useState(false)
  const inlineRoot = useRef<HTMLDivElement>(null)
  useLightDismiss(inlineRoot, open, () => setOpen(false))
  const options = OPTIONS.filter(option => !option.premiumOnly || premium)
  const current = OPTIONS.find(option => option.id === theme) ?? OPTIONS[0]
  const buttons = (
    <div role="group" aria-label="Theme" style={{ display: 'flex', gap: 6 }}>
      {options.map(option => {
        const active = theme === option.id
        return (
          <button key={option.id} onClick={() => {
            onSelect(option.id)
            setOpen(false)
          }} aria-pressed={active}
            style={{
              flex: variant === 'menu' ? 1 : undefined, padding: '5px 8px', fontSize: 12, whiteSpace: 'nowrap',
              background: active ? 'var(--blue-dim)' : 'transparent',
              color: active ? 'var(--blue)' : 'var(--text-secondary)',
              border: `1px solid ${active ? 'var(--blue)' : 'var(--border)'}`,
              borderRadius: 'var(--radius-sm)',
            }}>
            {option.label}
          </button>
        )
      })}
    </div>
  )
  if (variant === 'inline') {
    return (
      <div
        ref={inlineRoot}
        className="theme-picker-inline"
        onBlur={e => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOpen(false)
        }}
        style={{ position: 'relative', display: 'inline-flex' }}
      >
        <button
          type="button"
          aria-haspopup="menu"
          aria-expanded={open}
          aria-label={`Theme: ${current.label}`}
          onClick={() => setOpen(wasOpen => !wasOpen)}
          style={{
            display: 'inline-flex', alignItems: 'center', gap: 6,
            padding: '6px 10px', fontSize: 12, whiteSpace: 'nowrap',
            background: 'var(--blue-dim)', color: 'var(--blue)',
            border: '1px solid var(--blue)', borderRadius: 'var(--radius-sm)',
          }}
        >
          <span aria-hidden="true" className="theme-picker-icon">{current.icon}</span>
          <span className="theme-picker-name">{current.name}</span>
          <span aria-hidden="true" className="theme-picker-caret" style={{ fontSize: 10, lineHeight: 1 }}>▾</span>
        </button>
        {open && (
          <div
            className="menu-pop"
            role="menu"
            style={{
              position: 'absolute', top: 'calc(100% + 6px)', right: 0,
              minWidth: 132, padding: 8, zIndex: 120,
              background: 'var(--bg-card)', border: '1px solid var(--border)',
              borderRadius: 'var(--radius-sm)', boxShadow: 'var(--shadow)',
            }}
          >
            <div style={{ display: 'grid', gap: 6 }}>
              {options.map(option => {
                const active = theme === option.id
                return (
                  <button
                    key={option.id}
                    type="button"
                    role="menuitemradio"
                    aria-checked={active}
                    onClick={() => {
                      onSelect(option.id)
                      setOpen(false)
                    }}
                    style={{
                      display: 'flex', justifyContent: 'space-between', alignItems: 'center',
                      width: '100%', padding: '6px 8px', fontSize: 12, whiteSpace: 'nowrap',
                      background: active ? 'var(--blue-dim)' : 'transparent',
                      color: active ? 'var(--blue)' : 'var(--text-primary)',
                      border: `1px solid ${active ? 'var(--blue)' : 'transparent'}`,
                      borderRadius: 'var(--radius-sm)', textAlign: 'left',
                    }}
                  >
                    <span>{option.label}</span>
                  </button>
                )
              })}
            </div>
          </div>
        )}
      </div>
    )
  }
  return (
    <div style={{ padding: '8px 12px', borderTop: '1px solid var(--border)' }}>
      <div style={{
        fontSize: 10, fontWeight: 600, letterSpacing: '0.06em',
        textTransform: 'uppercase', color: 'var(--text-muted)', marginBottom: 6,
      }}>Theme</div>
      {buttons}
    </div>
  )
}
