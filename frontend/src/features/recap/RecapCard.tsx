import type { CSSProperties } from 'react'
import type { CardProps } from './recapCards'
import { BarChart, Bar, ResponsiveContainer, Tooltip } from 'recharts'

interface Props {
  card: CardProps
}

export default function RecapCard({ card }: Props) {
  const color =
    card.color === 'gain' ? 'var(--green)' :
    card.color === 'loss' ? 'var(--red)' :
    'var(--text)'

  return (
    <div style={wrap}>
      <p style={labelStyle}>{card.label}</p>
      <p style={{ ...valueStyle, color }}>{card.value}</p>
      <p style={subStyle}>{card.subLabel}</p>
      {card.chartData && (
        <div style={{ width: '100%', height: 120, marginTop: 16 }}>
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={card.chartData} margin={{ top: 0, right: 0, bottom: 0, left: 0 }}>
              <Tooltip
                contentStyle={{ background: 'var(--bg-secondary)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12 }}
                formatter={(val: unknown) => [Number(val).toLocaleString('en-IN', { maximumFractionDigits: 0 }), 'Value']}
                labelFormatter={(label: unknown) => `Year ${label}`}
              />
              <Bar dataKey="value" fill="var(--accent)" radius={[2, 2, 0, 0]} />
            </BarChart>
          </ResponsiveContainer>
        </div>
      )}
    </div>
  )
}

const wrap: CSSProperties = {
  display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center',
  padding: '32px 24px', textAlign: 'center', width: '100%',
}
const labelStyle: CSSProperties = {
  fontSize: 13, fontWeight: 600, letterSpacing: '0.08em', textTransform: 'uppercase',
  color: 'var(--text-muted)', marginBottom: 8,
}
const valueStyle: CSSProperties = {
  fontSize: 'clamp(2rem, 8vw, 4rem)', fontWeight: 800, lineHeight: 1.1,
  marginBottom: 8, wordBreak: 'break-word',
}
const subStyle: CSSProperties = {
  fontSize: 14, color: 'var(--text-secondary)',
}
