import type { ReactElement } from 'react'
import { CheckCircle, ExternalLink, XCircle } from 'lucide-react'
import type { Project } from './types'

/** Projects created through the setup page that wait for approval. Renders nothing without any. */
export function PendingProjectsCard({ projects, approvingId, rejectingId, onApprove, onReject }: {
  projects: Project[]
  approvingId: number | null
  rejectingId: number | null
  onApprove: (id: number) => void
  onReject: (id: number) => void
}): ReactElement | null {
  const pendingProjects = projects.filter((p) => p.status === 'pending')
  if (pendingProjects.length === 0) return null

  return (
    <div
      className="card"
      style={{
        border: '1px solid rgba(245,158,11,0.4)',
        padding: 0,
        marginBottom: '1.5rem',
      }}
    >
      <div
        style={{
          padding: '1rem 1.25rem',
          borderBottom: '1px solid rgba(245,158,11,0.2)',
          background: 'rgba(245,158,11,0.06)',
        }}
      >
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <span style={{ fontWeight: 700, fontSize: '0.875rem' }}>Pending Projects</span>
          <span
            style={{
              fontSize: 11,
              fontWeight: 700,
              background: 'rgba(245,158,11,0.15)',
              color: '#f59e0b',
              border: '1px solid rgba(245,158,11,0.35)',
              borderRadius: 99,
              padding: '0.1rem 0.5rem',
              textTransform: 'uppercase',
              letterSpacing: '0.05em',
            }}
          >
            {pendingProjects.length}
          </span>
        </div>
        <div style={{ fontSize: '0.8125rem', color: 'var(--text-muted)', marginTop: 2 }}>
          These projects were created via the setup page and are awaiting approval.
        </div>
      </div>
      {pendingProjects.map((p) => (
        <div
          key={p.id}
          style={{
            padding: '0.875rem 1.25rem',
            borderBottom: '1px solid var(--border)',
            display: 'flex',
            flexWrap: 'wrap',
            alignItems: 'center',
            gap: 12,
          }}
        >
          <div style={{ flex: 1, minWidth: 0 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <span style={{ fontSize: '0.875rem', fontWeight: 600 }}>{p.name}</span>
              <span
                style={{
                  fontSize: 11,
                  fontWeight: 700,
                  background: 'rgba(245,158,11,0.1)',
                  color: '#f59e0b',
                  border: '1px solid rgba(245,158,11,0.3)',
                  borderRadius: 99,
                  padding: '0.1rem 0.5rem',
                }}
              >
                pending
              </span>
            </div>
            <div style={{ fontSize: '0.75rem', color: 'var(--text-muted)', marginTop: 2 }}>
              {p.slug}
            </div>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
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
            <button
              onClick={() => onReject(p.id)}
              disabled={rejectingId === p.id}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 5,
                background: 'rgba(239,68,68,0.1)',
                border: '1px solid rgba(239,68,68,0.3)',
                borderRadius: '0.5rem',
                color: 'var(--error)',
                padding: '0.375rem 0.75rem',
                cursor: rejectingId === p.id ? 'not-allowed' : 'pointer',
                fontSize: '0.8125rem',
                fontWeight: 700,
                fontFamily: 'inherit',
              }}
            >
              <XCircle size={13} />
              {rejectingId === p.id ? 'Rejecting...' : 'Reject'}
            </button>
            <button
              onClick={() => onApprove(p.id)}
              disabled={approvingId === p.id}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 5,
                background: approvingId === p.id ? '#1a4a2e' : 'rgba(16,185,129,0.1)',
                border: '1px solid rgba(16,185,129,0.3)',
                borderRadius: '0.5rem',
                color: 'var(--success)',
                padding: '0.375rem 0.75rem',
                cursor: approvingId === p.id ? 'not-allowed' : 'pointer',
                fontSize: '0.8125rem',
                fontWeight: 700,
                fontFamily: 'inherit',
              }}
            >
              <CheckCircle size={13} />
              {approvingId === p.id ? 'Approving...' : 'Approve'}
            </button>
          </div>
        </div>
      ))}
    </div>
  )
}
