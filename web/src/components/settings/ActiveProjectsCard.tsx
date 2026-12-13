import type { ReactElement } from 'react'
import { ExternalLink } from 'lucide-react'
import { ProjectAPIKeys } from '../ProjectAPIKeys'
import { formatNumber } from './format'
import type { Project, ProjectStats } from './types'

/** Approved projects with their span and error counts, setup link and API keys. */
export function ActiveProjectsCard({ projects, statsMap }: {
  projects: Project[]
  statsMap: Record<number, ProjectStats>
}): ReactElement {
  const activeProjects = projects.filter((p) => p.status !== 'pending')

  return (
    <div className="card" style={{ padding: 0 }}>
      <div
        style={{
          padding: '1rem 1.25rem',
          borderBottom: '1px solid var(--border)',
        }}
      >
        <span style={{ fontWeight: 700, fontSize: '0.875rem' }}>Projects</span>
      </div>
      {activeProjects.length === 0 && projects.length === 0 ? (
        <div
          style={{
            padding: '2rem',
            textAlign: 'center',
            color: 'var(--text-muted)',
            fontSize: '0.875rem',
          }}
        >
          No projects yet. Use the setup URL above to create one.
        </div>
      ) : (
        activeProjects.map((p) => {
          const stats = statsMap[p.id]
          const errorRate = stats && stats.spanCount > 0
            ? ((stats.errorCount / stats.spanCount) * 100).toFixed(1)
            : null
          return (
            <div
              key={p.id}
              style={{
                padding: '1rem 1.25rem',
                borderBottom: '1px solid var(--border)',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8, flexWrap: 'wrap' }}>
                <span style={{ fontSize: '0.875rem', fontWeight: 600 }}>{p.name}</span>
                <span
                  style={{
                    fontSize: 11,
                    fontWeight: 700,
                    background: 'rgba(34,197,94,0.15)',
                    color: '#22c55e',
                    borderRadius: 99,
                    padding: '0.1rem 0.5rem',
                  }}
                >
                  {p.status}
                </span>
                <span className="mono text-muted" style={{ fontSize: '0.75rem' }}>
                  {p.slug}
                </span>
                {stats && (
                  <div style={{ display: 'flex', gap: 12, alignItems: 'center', fontSize: '0.75rem', marginLeft: 4 }}>
                    <span style={{ color: 'var(--text-muted)' }}>
                      <strong style={{ color: 'var(--text)', fontWeight: 700 }}>{formatNumber(stats.spanCount)}</strong> spans
                    </span>
                    {stats.errorCount > 0 && (
                      <span style={{ color: 'var(--text-muted)' }}>
                        <strong style={{ color: '#ef4444', fontWeight: 700 }}>{formatNumber(stats.errorCount)}</strong> errors
                        {errorRate && <span style={{ marginLeft: 3 }}>({errorRate}%)</span>}
                      </span>
                    )}
                  </div>
                )}
                <div style={{ marginLeft: 'auto', display: 'flex', gap: 6, alignItems: 'center' }}>
                  <a
                    href={`/api/v1/setup/${encodeURIComponent(p.slug)}`}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="btn btn-sm"
                    style={{ textDecoration: 'none', display: 'flex', alignItems: 'center', gap: 4 }}
                  >
                    <ExternalLink size={13} />
                    Setup
                  </a>
                </div>
              </div>
              <ProjectAPIKeys projectId={p.id} />
            </div>
          )
        })
      )}
    </div>
  )
}
