import { ProjectSettingsTable, SaveError, type InputColumn } from './ProjectSettingsTable'
import { useProjectSettings, type SettingsMap } from './useProjectSettings'

type RetentionCapFields = {
  maxHours: string   // '' means no age cap
  maxTraces: string  // '' means no count cap
}

const RETENTION_CAP_COLUMNS: InputColumn<RetentionCapFields>[] = [
  { field: 'maxHours', header: 'Max hours', min: '1', placeholder: '∞' },
  { field: 'maxTraces', header: 'Max traces', min: '1', placeholder: '∞' },
]

const readRetentionCapRow = (id: number, settings: SettingsMap): RetentionCapFields => ({
  maxHours: settings[`retention.max_hours.project.${id}`] ?? '',
  maxTraces: settings[`retention.max_traces.project.${id}`] ?? '',
})

export function PerProjectRetentionPanel() {
  const { rows, loading, saving, savedKey, saveError, setField, save } =
    useProjectSettings(readRetentionCapRow)

  if (loading) return <div className="skeleton" style={{ height: 120, marginBottom: '1.5rem' }} />

  return (
    <div className="card" style={{ marginBottom: '1.5rem' }}>
      <div style={{ fontWeight: 700, fontSize: '0.875rem', marginBottom: '0.25rem' }}>
        Per-project Retention Caps
      </div>
      <div style={{ fontSize: '0.6875rem', color: 'var(--text-muted)', marginBottom: '1rem' }}>
        Cap a project to a maximum age (hours) and/or a maximum number of traces; the
        oldest non-error traces beyond the limit are dropped. Error traces and metrics
        are always kept. Leave blank for no cap. Applies within a few minutes.
      </div>

      <ProjectSettingsTable
        rows={rows}
        columns={RETENTION_CAP_COLUMNS}
        rowKey={r => `retention.project.${r.id}`}
        saving={saving}
        savedKey={savedKey}
        onChange={setField}
        // One PUT carries both keys for the row; an empty value clears that cap.
        onSave={r => void save(`retention.project.${r.id}`, {
          [`retention.max_hours.project.${r.id}`]: r.maxHours,
          [`retention.max_traces.project.${r.id}`]: r.maxTraces,
        })}
      />
      <SaveError message={saveError} />
    </div>
  )
}
