import { useState, useEffect, useCallback } from 'react'
import { fetchJSON } from '../../api/client'

type ProjectInfo = {
  id: number
  slug: string
  name: string
  status: string
  createdAt: string
}

export type SettingsMap = Record<string, string>

// One editable row per active project: its id and slug plus the string fields
// the panel reads out of the settings map.
export type ProjectRow<F extends Record<string, string>> = { id: number; slug: string } & F

export function saveFailureMessage(err: unknown): string {
  return err instanceof Error && err.message ? err.message : 'Save failed'
}

// The fetch-and-save state machine the per-project settings panels share. It
// loads /api/v1/projects and /api/v1/settings once, keeps the active projects
// sorted by slug as editable rows, and saves any patch under a caller-chosen
// key so the panel can show a spinner and a tick next to the right button. A
// rejected save leaves the form as typed and exposes the reason.
export function useProjectSettings<F extends Record<string, string>>(
  readRow: (projectId: number, settings: SettingsMap) => F,
) {
  const [rows, setRows] = useState<ProjectRow<F>[]>([])
  const [settings, setSettings] = useState<SettingsMap>({})
  const [saving, setSaving] = useState<string | null>(null)
  const [savedKey, setSavedKey] = useState<string | null>(null)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)

  // Panels pass a module-level readRow, so this loads once on mount.
  useEffect(() => {
    Promise.all([
      fetchJSON<ProjectInfo[]>('/api/v1/projects'),
      fetchJSON<SettingsMap>('/api/v1/settings'),
    ]).then(([projs, loaded]) => {
      const all = loaded ?? {}
      setSettings(all)
      if (projs) {
        setRows(
          projs
            .filter(p => p.status === 'active')
            .sort((a, b) => a.slug.localeCompare(b.slug))
            .map(p => ({ id: p.id, slug: p.slug, ...readRow(p.id, all) })),
        )
      }
    }).catch(() => {}).finally(() => setLoading(false))
  }, [readRow])

  const setField = useCallback((projectId: number, field: keyof F & string, value: string) => {
    setRows(rs => rs.map(r => (r.id === projectId ? { ...r, [field]: value } : r)))
  }, [])

  const save = useCallback(async (key: string, patch: SettingsMap) => {
    setSaving(key)
    setSaveError(null)
    try {
      await fetchJSON('/api/v1/settings', { method: 'PUT', body: JSON.stringify(patch) })
      setSavedKey(key)
      setTimeout(() => setSavedKey(null), 1500)
    } catch (err) {
      setSaveError(saveFailureMessage(err))
    } finally {
      setSaving(null)
    }
  }, [])

  return { rows, settings, loading, saving, savedKey, saveError, setField, save }
}
