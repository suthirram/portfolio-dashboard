import { useState } from 'react'
import {
  PieChart, Pie, Cell, Tooltip, ResponsiveContainer,
  BarChart, Bar, XAxis, YAxis, CartesianGrid, Legend,
} from 'recharts'
import type { TooltipContentProps } from 'recharts'
import type { NameType, ValueType } from 'recharts/types/component/DefaultTooltipContent'
import type { HoldingWithPrice } from '../types'
import SectorAllocation from '../features/holdings/SectorAllocation'
import type { SectorSelection } from '../features/holdings/classification'
import type { CurrencyCode } from '../features/holdings/groupByCurrency'
import type { SectorColorMap } from '../features/holdings/sectorColors'

const COLORS = ['#4f8ef7', '#00c896', '#a78bfa', '#fbbf24', '#ff4d6d', '#38bdf8', '#fb923c', '#34d399', '#f472b6', '#60a5fa']

const fmt = (value: number) => `₹${Math.abs(value).toLocaleString('en-IN', { maximumFractionDigits: 0 })}`

const CustomTooltip = ({ active, payload }: TooltipContentProps<ValueType, NameType>) => {
  if (!active || !payload?.length) return null
  const entry = payload[0]
  const value = typeof entry.value === 'number' ? entry.value : 0
  return (
    <div style={{ background: 'var(--bg-card)', border: '1px solid var(--border)', borderRadius: 8, padding: '10px 14px', fontSize: 12 }}>
      <div style={{ fontWeight: 600, marginBottom: 4 }}>{entry.name}</div>
      <div style={{ color: 'var(--text-secondary)' }}>{fmt(value)}</div>
    </div>
  )
}

const PnLTooltip = ({ active, payload, label }: TooltipContentProps<ValueType, NameType>) => {
  if (!active || !payload?.length) return null
  return (
    <div style={{ background: 'var(--bg-card)', border: '1px solid var(--border)', borderRadius: 8, padding: '10px 14px', fontSize: 12 }}>
      <div style={{ fontWeight: 600, marginBottom: 6 }}>{label}</div>
      {payload.map(entry => (
        <div key={String(entry.name ?? '')} style={{ color: entry.fill, marginBottom: 2 }}>
          {entry.name}: {fmt(typeof entry.value === 'number' ? entry.value : 0)}
        </div>
      ))}
    </div>
  )
}

type ChartView = 'allocation' | 'pnl' | 'exchange' | 'sectors'

interface ChartsProps {
  holdings: HoldingWithPrice[]
  onSelectSector?: (selection: SectorSelection) => void
  sectorColors?: Map<CurrencyCode, SectorColorMap>
}

export default function Charts({ holdings, onSelectSector, sectorColors }: ChartsProps) {
  const [view, setView] = useState<ChartView>('allocation')

  // Allocation by current value
  const allocationData = holdings
    .filter(holding => (holding.current_value ?? 0) > 0)
    .map(holding => ({ name: holding.script, value: holding.current_value ?? 0 }))
    .sort((left, right) => right.value - left.value)

  // P&L bar chart
  const pnlData = holdings
    .filter(holding => holding.unrealized_pnl !== 0 || holding.realized_pnl !== 0)
    .map(holding => ({
      name: holding.script,
      unrealised: holding.unrealized_pnl || 0,
      realised: holding.realized_pnl || 0,
    }))
    .sort((left, right) => (right.unrealised + right.realised) - (left.unrealised + left.realised))
    .slice(0, 15) // top 15

  // Exchange breakdown
  const byExchange = holdings.reduce<Record<string, number>>((acc, holding) => {
    const key = holding.exchange || 'OTHER'
    acc[key] = (acc[key] || 0) + (holding.current_value || holding.cost_price || 0)
    return acc
  }, {})
  const exchangeData = Object.entries(byExchange).map(([name, value]) => ({ name, value }))

  const BTN = (key: ChartView, label: string) => (
    <button key={key} className="seg-btn" aria-pressed={view === key} onClick={() => setView(key)}>
      {label}
    </button>
  )

  return (
    <div style={{ background: 'var(--bg-card)', border: '1px solid var(--border)', borderRadius: 'var(--radius)', padding: 20 }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, alignItems: 'center', justifyContent: 'space-between', marginBottom: 20 }}>
        <h3 style={{ fontSize: 14, fontWeight: 600 }}>Charts</h3>
        <div className="seg-group" style={{ display: 'flex', flexWrap: 'wrap' }}>
          {BTN('allocation', 'Allocation')}
          {BTN('pnl', 'P&L')}
          {BTN('exchange', 'By Exchange')}
          {BTN('sectors', 'Sectors')}
        </div>
      </div>
      {view === 'sectors' && <SectorAllocation holdings={holdings} onSelectSector={onSelectSector} sectorColors={sectorColors} />}

      {view === 'allocation' && (
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 24, alignItems: 'center' }}>
          <ResponsiveContainer width="100%" height={260}>
            <PieChart>
              <Pie data={allocationData} dataKey="value" nameKey="name" cx="50%" cy="50%"
                innerRadius={70} outerRadius={110} paddingAngle={2}>
                {allocationData.map((_, i) => <Cell key={i} fill={COLORS[i % COLORS.length]} />)}
              </Pie>
              <Tooltip content={CustomTooltip} />
            </PieChart>
          </ResponsiveContainer>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6, maxHeight: 260, overflowY: 'auto' }}>
            {allocationData.map((entry, i) => {
              const total = allocationData.reduce((sum, item) => sum + item.value, 0)
              const pct = total ? ((entry.value / total) * 100).toFixed(1) : 0
              return (
                <div key={entry.name} style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <div style={{ width: 10, height: 10, borderRadius: '50%', background: COLORS[i % COLORS.length], flexShrink: 0 }} />
                  <span style={{ flex: 1, fontSize: 12, color: 'var(--text-secondary)' }}>{entry.name}</span>
                  <span style={{ fontSize: 12, color: 'var(--text-muted)' }}>{pct}%</span>
                </div>
              )
            })}
          </div>
        </div>
      )}

      {view === 'pnl' && (
        <ResponsiveContainer width="100%" height={280}>
          <BarChart data={pnlData} margin={{ left: 20, right: 10 }}>
            <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" />
            <XAxis dataKey="name" tick={{ fill: 'var(--text-muted)', fontSize: 11 }} angle={-30} textAnchor="end" interval={0} height={60} />
            <YAxis tickFormatter={(value) => `₹${(value / 1000).toFixed(0)}k`} tick={{ fill: 'var(--text-muted)', fontSize: 11 }} />
            <Tooltip content={PnLTooltip} />
            <Legend wrapperStyle={{ fontSize: 12, color: 'var(--text-secondary)' }} />
            <Bar dataKey="unrealised" name="Unrealised" fill="#4f8ef7" radius={[3, 3, 0, 0]} />
            <Bar dataKey="realised" name="Realised" fill="#00c896" radius={[3, 3, 0, 0]} />
          </BarChart>
        </ResponsiveContainer>
      )}

      {view === 'exchange' && (
        <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 24, alignItems: 'center' }}>
          <ResponsiveContainer width="100%" height={260}>
            <PieChart>
              <Pie data={exchangeData} dataKey="value" nameKey="name" cx="50%" cy="50%"
                outerRadius={110} paddingAngle={3} label={({ name, percent }) => `${name} ${((percent ?? 0) * 100).toFixed(0)}%`}
                labelLine={{ stroke: 'var(--text-muted)' }}>
                {exchangeData.map((_, i) => <Cell key={i} fill={COLORS[i % COLORS.length]} />)}
              </Pie>
              <Tooltip content={CustomTooltip} />
            </PieChart>
          </ResponsiveContainer>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            {exchangeData.map((entry, i) => {
              const total = exchangeData.reduce((sum, item) => sum + item.value, 0)
              return (
                <div key={entry.name}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 4 }}>
                    <span style={{ fontSize: 12, display: 'flex', alignItems: 'center', gap: 6 }}>
                      <span style={{ width: 10, height: 10, borderRadius: '50%', background: COLORS[i % COLORS.length], display: 'inline-block' }} />
                      {entry.name}
                    </span>
                    <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>{fmt(entry.value)}</span>
                  </div>
                  <div style={{ height: 4, background: 'var(--border)', borderRadius: 2 }}>
                    <div style={{ height: '100%', background: COLORS[i % COLORS.length], borderRadius: 2, width: `${total ? (entry.value / total) * 100 : 0}%` }} />
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}
