import { useState } from 'react'
import { ProjectSettingsTable, SaveError, type InputColumn } from './ProjectSettingsTable'
import { useProjectSettings, type SettingsMap } from './useProjectSettings'

const GLOBAL_RATIO_KEY = 'ingest.sample_ratio.default'

type SamplingFields = { ratio: string }  // '' means use global default

const SAMPLING_COLUMNS: InputColumn<SamplingFields>[] = [
  { field: 'ratio', header: '1 in N', min: '1', placeholder: '' },
]

const readSamplingRow = (id: number, settings: SettingsMap): SamplingFields => ({
  ratio: settings[`ingest.sample_ratio.project.${id}`] ?? '',
})

function ratioLabel(ratio: string): string {
  const n = parseInt(ratio, 10)
  if (!ratio || isNaN(n) || n <= 0) return 'default'
  if (n === 1) return 'all'
  return `1 in ${n.toLocaleString()}`
}

export function SamplingSettingsPanel() {
  const { rows, settings, loading, saving, savedKey, saveError, setField, save } =
    useProjectSettings(readSamplingRow)
  // Until the operator types, the box shows the stored default.
  const [globalEdit, setGlobalRatio] = useState<string | null>(null)
  const globalRatio = globalEdit ?? settings[GLOBAL_RATIO_KEY] ?? ''

  if (loading) return <div className="skeleton" style={{ height: 120, marginBottom: '1.5rem' }} />

  const columns = SAMPLING_COLUMNS.map(c => ({ ...c, placeholder: `${globalRatio || '1000'}` }))

  return (
    <div className="card" style={{ marginBottom: '1.5rem' }}>
      <div style={{ fontWeight: 700, fontSize: '0.875rem', marginBottom: '0.25rem' }}>
        Ingest Sampling
      </div>
      <div style={{ fontSize: '0.6875rem', color: 'var(--text-muted)', marginBottom: '1rem' }}>
        Keep 1 in N traces. Error traces are always kept in full regardless of ratio.
        Changes take effect within 60 seconds. Leave blank to use the global default.
      </div>

      {/* Global default */}
      <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '1rem', flexWrap: 'wrap' }}>
        <span style={{ fontSize: '0.8125rem', minWidth: 120 }}>Global default</span>
        <input
          type="number"
          min="1"
          placeholder="1000"
          value={globalRatio}
          onChange={e => setGlobalRatio(e.target.value)}
          style={{ padding: '0.3rem 0.5rem', fontSize: '0.8125rem', width: 90, textAlign: 'right' }}
        />
        <span style={{ fontSize: '0.75rem', color: 'var(--text-muted)' }}>
          → {ratioLabel(globalRatio || '1000')}
        </span>
        <button
          onClick={() => void save(GLOBAL_RATIO_KEY, { [GLOBAL_RATIO_KEY]: globalRatio })}
          disabled={saving === GLOBAL_RATIO_KEY}
          className="btn btn-sm"
        >
          {savedKey === GLOBAL_RATIO_KEY ? '✓' : saving === GLOBAL_RATIO_KEY ? '…' : 'Save'}
        </button>
      </div>

      <ProjectSettingsTable
        rows={rows}
        columns={columns}
        derived={{ header: 'Effective', render: r => ratioLabel(r.ratio || globalRatio || '1000') }}
        rowKey={r => `ingest.sample_ratio.project.${r.id}`}
        saving={saving}
        savedKey={savedKey}
        onChange={setField}
        onSave={r => {
          const key = `ingest.sample_ratio.project.${r.id}`
          void save(key, { [key]: r.ratio })
        }}
      />
      <SaveError message={saveError} />

      <div style={{ fontSize: '0.6875rem', color: 'var(--text-muted)', marginTop: '0.75rem' }}>
        Per-operation overrides can be set via the settings API:
        <code style={{ marginLeft: 6, fontSize: '0.6875rem', opacity: 0.8 }}>
          ingest.sample_ratio.project.{'{id}'}.op.{'{operation}'}
        </code>
      </div>
    </div>
  )
}
