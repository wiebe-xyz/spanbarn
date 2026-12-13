import { useState, type ReactElement } from 'react'
import { Zap } from 'lucide-react'
import { trackConversion } from '../../funnelbarn'
import { SetupGuideNotice, type SetupResult } from '../SetupGuideNotice'

/** Creates a pending project and shows its setup guide, which holds the ingest key once. */
export function QuickSetupCard({ onCreated, onError }: {
  onCreated: () => Promise<void>
  onError: (message: string) => void
}): ReactElement {
  const [setupSlug, setSetupSlug] = useState('')
  const [creatingSetup, setCreatingSetup] = useState(false)
  const [setupResult, setSetupResult] = useState<SetupResult | null>(null)

  // The guide is served to a signed-in session only. POST creates the pending
  // project and its key and returns the guide, which holds the key this one
  // time; the project's row below then links to the guide without it.
  const handleCreateSetup = async () => {
    const slug = setupSlug.trim()
    setCreatingSetup(true)
    try {
      const res = await fetch(`/api/v1/setup/${encodeURIComponent(slug)}`, { method: 'POST', credentials: 'same-origin' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      if (res.status === 201) trackConversion('project_created', { slug })
      setSetupResult({ slug, created: res.status === 201, guide: await res.text() })
      setSetupSlug('')
      await onCreated()
    } catch (e) {
      onError(`Setup failed: ${String(e)}`)
    } finally {
      setCreatingSetup(false)
    }
  }

  return (
    <div
      className="card"
      style={{
        border: '1px solid rgba(59,130,246,0.3)',
        marginBottom: '1.5rem',
      }}
    >
      <div style={{ display: 'flex', alignItems: 'flex-start', gap: 12 }}>
        <Zap size={20} color="#3b82f6" style={{ flexShrink: 0, marginTop: 2 }} />
        <div style={{ flex: 1 }}>
          <div style={{ fontWeight: 700, fontSize: '0.875rem', marginBottom: 4 }}>
            Quick Setup
          </div>
          <div style={{ fontSize: '0.8125rem', color: 'var(--text-muted)', marginBottom: 12 }}>
            Create a project with an ingest API key and a setup guide: a markdown page with OTel
            integration examples to hand to an LLM or developer. The ingest key is shown once, here,
            when the project is created. The project's Setup link shows the guide without it.
          </div>
          <form
            onSubmit={e => {
              e.preventDefault()
              void handleCreateSetup()
            }}
            style={{ display: 'flex', alignItems: 'center', gap: 8 }}
          >
            <input
              type="text"
              value={setupSlug}
              onChange={e => setSetupSlug(e.target.value)}
              placeholder="your-project-slug"
              aria-label="Project slug"
              style={{ flex: 1, minWidth: 0, padding: '0.375rem 0.5rem', fontSize: '0.8125rem' }}
            />
            <button type="submit" className="btn btn-sm" disabled={creatingSetup || setupSlug.trim() === ''}>
              {creatingSetup ? 'Creating...' : 'Create project'}
            </button>
          </form>
          <div style={{ fontSize: '0.75rem', color: 'var(--text-muted)', marginTop: 8 }}>
            The project appears below as &quot;pending&quot; until you approve it.
          </div>
          {setupResult && <SetupGuideNotice result={setupResult} onDismiss={() => setSetupResult(null)} />}
        </div>
      </div>
    </div>
  )
}
