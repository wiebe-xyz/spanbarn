import { useState, useEffect, useCallback, type ReactElement, type FormEvent } from 'react'
import { Bell, Plus } from 'lucide-react'
import { api } from '../api/client'
import type { Alert } from '../api/types'
import { AlertFormModal } from '../components/alerts/AlertFormModal'
import { AlertRow } from '../components/alerts/AlertRow'
import { useTimeRange } from '../contexts/useTimeRange'
import { alertToForm, emptyForm, validateAlertForm, alertPayload, type AlertFormState } from '../utils/alertForm'

export function AlertsPage(): ReactElement {
  const { range } = useTimeRange()
  const [alerts, setAlerts] = useState<Alert[]>([])
  const [loading, setLoading] = useState(true)
  const [showForm, setShowForm] = useState(false)
  const [editId, setEditId] = useState<number | null>(null)
  const [form, setForm] = useState<AlertFormState>(emptyForm())
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [defaultProjectId, setDefaultProjectId] = useState(0)

  const load = useCallback(async () => {
    try {
      const [data, projects] = await Promise.all([
        api.listAlerts(),
        api.listProjects().catch(() => [] as { id: number; slug: string; name: string; status: string }[]),
      ])
      setAlerts(data ?? [])
      const active = (projects ?? []).find(p => p.status === 'active') ?? (projects ?? [])[0]
      if (active) setDefaultProjectId(active.id)
    } catch {
      // handled by client
    } finally {
      setLoading(false)
    }
  }, [])

  // Initial fetch on mount. The cascading-renders warning is a false positive
  // here: `load` is a stable useCallback (empty deps) and the setState calls
  // run after an async network round-trip, not synchronously inside the effect.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load() }, [load])

  const openCreate = () => {
    setEditId(null)
    setForm(emptyForm())
    setError('')
    setShowForm(true)
  }

  const openEdit = (a: Alert) => {
    setEditId(a.id)
    setForm(alertToForm(a))
    setError('')
    setShowForm(true)
  }

  const closeForm = () => {
    setShowForm(false)
    setEditId(null)
    setError('')
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    const problem = validateAlertForm(form, defaultProjectId)
    if (problem) { setError(problem); return }
    const payload = alertPayload(form, defaultProjectId)

    setSaving(true)
    try {
      if (editId !== null) {
        await api.updateAlert(editId, payload)
      } else {
        await api.createAlert(payload)
      }
      await load()
      closeForm()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save alert')
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async (id: number) => {
    if (!confirm('Delete this alert?')) return
    try {
      await api.deleteAlert(id)
      setAlerts((prev) => prev.filter((a) => a.id !== id))
    } catch {
      // handled by client
    }
  }

  const handleToggleEnabled = async (a: Alert) => {
    try {
      await api.updateAlert(a.id, { ...a, enabled: !a.enabled })
      setAlerts((prev) => prev.map((x) => x.id === a.id ? { ...x, enabled: !x.enabled } : x))
    } catch {
      // handled by client
    }
  }

  return (
    <div>
      {/* Header */}
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          marginBottom: '1.5rem',
          flexWrap: 'wrap',
          gap: '0.75rem',
        }}
      >
        <h2 style={{ fontSize: '1.25rem', fontWeight: 700 }}>Alerts</h2>
        <button className="btn btn-primary" onClick={openCreate}>
          <Plus size={15} />
          New alert
        </button>
      </div>

      {/* Alert list */}
      {loading ? (
        <div className="card">
          {Array.from({ length: 3 }).map((_, i) => (
            <div key={i} style={{ display: 'flex', gap: '1rem', padding: '1rem 0', borderBottom: i < 2 ? '1px solid var(--border)' : 'none' }}>
              <div className="skeleton" style={{ width: 120, height: 18 }} />
              <div className="skeleton" style={{ width: 80, height: 18 }} />
              <div className="skeleton" style={{ flex: 1, height: 18 }} />
            </div>
          ))}
        </div>
      ) : alerts.length === 0 ? (
        <div
          className="card"
          style={{ textAlign: 'center', padding: '3rem', color: 'var(--text-muted)' }}
        >
          <Bell size={32} style={{ marginBottom: '0.75rem', opacity: 0.4 }} />
          <p style={{ marginBottom: '0.5rem' }}>No alerts configured</p>
          <p style={{ fontSize: '0.875rem' }}>
            Create an alert to be notified when latency or error rate exceeds a threshold.
          </p>
        </div>
      ) : (
        <div className="card" style={{ padding: 0, overflow: 'hidden' }}>
          <div style={{ overflowX: 'auto' }}>
            <table>
              <thead>
                <tr>
                  <th style={{ textAlign: 'left' }}>Service / Operation</th>
                  <th style={{ textAlign: 'left' }}>Type</th>
                  <th style={{ textAlign: 'left' }}>Condition</th>
                  <th style={{ textAlign: 'left' }}>Notify</th>
                  <th style={{ textAlign: 'left' }}>Last triggered</th>
                  <th style={{ textAlign: 'left' }}>Status</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {alerts.map((a) => (
                  <AlertRow
                    key={a.id}
                    alert={a}
                    onToggleEnabled={handleToggleEnabled}
                    onEdit={openEdit}
                    onDelete={handleDelete}
                  />
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {showForm && (
        <AlertFormModal
          editing={editId !== null}
          form={form}
          setForm={setForm}
          error={error}
          saving={saving}
          range={range}
          onSubmit={handleSubmit}
          onClose={closeForm}
        />
      )}
    </div>
  )
}
