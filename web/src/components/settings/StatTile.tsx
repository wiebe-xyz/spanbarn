import type { ReactElement } from 'react'

export function StatTile({ label, icon, value, sub, loading }: { label: string; icon?: ReactElement; value: string | null; sub?: string; loading?: boolean }) {
  return (
    <div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 4 }}>
        {icon}
        <span style={{ fontSize: '0.75rem', color: 'var(--text-muted)' }}>{label}</span>
      </div>
      {loading || value === null
        ? <div className="skeleton" style={{ height: 22, width: 80 }} />
        : <div style={{ fontSize: '1.125rem', fontWeight: 700 }}>{value}</div>}
      {sub && <div style={{ fontSize: '0.6875rem', color: 'var(--text-muted)' }}>{sub}</div>}
    </div>
  )
}
