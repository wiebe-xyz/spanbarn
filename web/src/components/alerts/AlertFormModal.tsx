import type { CSSProperties, Dispatch, FormEvent, ReactElement, SetStateAction } from 'react'
import { X } from 'lucide-react'
import { ServiceSelect } from '../ServiceSelect'
import type { AlertFormState, AlertType } from '../../utils/alertForm'
import { ALERT_KINDS, ALERT_KIND_ORDER } from '../../utils/alertKinds'

const inputStyle: CSSProperties = {
  width: '100%',
  padding: '0.5rem 0.75rem',
  background: 'var(--surface)',
  border: '1px solid var(--border)',
  borderRadius: '0.5rem',
  color: 'var(--text)',
  fontSize: '0.875rem',
  boxSizing: 'border-box',
}

const labelStyle: CSSProperties = {
  display: 'block',
  fontSize: '0.75rem',
  color: 'var(--text-muted)',
  marginBottom: '0.25rem',
  fontWeight: 500,
}

type AlertFormModalProps = {
  editing: boolean
  form: AlertFormState
  setForm: Dispatch<SetStateAction<AlertFormState>>
  error: string
  saving: boolean
  range: string
  onSubmit: (e: FormEvent) => Promise<void>
  onClose: () => void
}

// AlertFormModal is the create and edit dialog. The alert kind picks which
// fields it offers (see ALERT_KINDS).
export function AlertFormModal({ editing, form, setForm, error, saving, range, onSubmit, onClose }: AlertFormModalProps): ReactElement {
  const formKind = ALERT_KINDS[form.type]
  return (
    <div
      style={{
        position: 'fixed',
        inset: 0,
        background: 'rgba(0,0,0,0.6)',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        zIndex: 100,
        padding: '1rem',
      }}
      onClick={(e) => { if (e.target === e.currentTarget) onClose() }}
    >
      <div
        className="card"
        style={{ width: '100%', maxWidth: 520, maxHeight: '90vh', overflowY: 'auto' }}
      >
        {/* Modal header */}
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            marginBottom: '1.25rem',
          }}
        >
          <h3 style={{ fontSize: '1rem', fontWeight: 700 }}>
            {editing ? 'Edit alert' : 'New alert'}
          </h3>
          <button className="btn" style={{ padding: '0.25rem' }} onClick={onClose}>
            <X size={16} />
          </button>
        </div>

        <form onSubmit={(e) => { void onSubmit(e) }}>
          <div style={{ display: 'grid', gap: '1rem' }}>
            {/* Alert type selector first — it switches the rest of the form. */}
            <div>
              <label style={labelStyle}>Alert type *</label>
              <select
                style={{ ...inputStyle, appearance: 'auto' }}
                value={form.type}
                onChange={(e) => setForm((f) => ({ ...f, type: e.target.value as AlertType }))}
              >
                {ALERT_KIND_ORDER.map((type) => (
                  <option key={type} value={type}>{ALERT_KINDS[type].optionLabel}</option>
                ))}
              </select>
            </div>

            {formKind.scope === 'metric' ? (
              <>
                {/* Metric name + aggregation */}
                <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: '0.75rem' }}>
                  <div>
                    <label style={labelStyle}>Metric name *</label>
                    <input
                      style={inputStyle}
                      placeholder="e.g. http.server.active_requests"
                      value={form.metricName}
                      onChange={(e) => setForm((f) => ({ ...f, metricName: e.target.value }))}
                    />
                  </div>
                  <div>
                    <label style={labelStyle}>Aggregation</label>
                    <select
                      style={{ ...inputStyle, appearance: 'auto' }}
                      value={form.metricAgg}
                      onChange={(e) => setForm((f) => ({ ...f, metricAgg: e.target.value }))}
                    >
                      <option value="avg">Average</option>
                      <option value="last">Last value</option>
                      <option value="p95">p95 (histograms)</option>
                      <option value="rate">Rate /s (counters)</option>
                    </select>
                  </div>
                </div>
                {/* Label filters */}
                <div>
                  <label style={labelStyle}>Label filters (optional)</label>
                  <input
                    style={inputStyle}
                    placeholder="e.g. service.name=api, route=/checkout"
                    value={form.labelFilters}
                    onChange={(e) => setForm((f) => ({ ...f, labelFilters: e.target.value }))}
                  />
                </div>
              </>
            ) : (
              <>
                {/* Service */}
                <div>
                  <label style={labelStyle}>Service *</label>
                  <ServiceSelect
                    value={form.service}
                    onChange={(v) => setForm((f) => ({ ...f, service: v }))}
                    range={range}
                  />
                </div>

                {/* Operation */}
                <div>
                  <label style={labelStyle}>Operation (optional)</label>
                  <input
                    style={inputStyle}
                    placeholder="e.g. GET /api/users — leave blank for all operations"
                    value={form.operation}
                    onChange={(e) => setForm((f) => ({ ...f, operation: e.target.value }))}
                  />
                </div>
              </>
            )}

            {/* Threshold */}
            <div>
              <label style={labelStyle}>{formKind.thresholdLabel} *</label>
              <input
                style={inputStyle}
                type="number"
                min="0"
                step={formKind.thresholdStep}
                placeholder={formKind.thresholdPlaceholder}
                value={form.threshold}
                onChange={(e) => setForm((f) => ({ ...f, threshold: e.target.value }))}
                required
              />
            </div>

            {/* Windows */}
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: '0.75rem' }}>
              {formKind.window === 'for' ? (
                <div>
                  <label style={labelStyle} htmlFor="alert-for-minutes">For (min)</label>
                  <input
                    id="alert-for-minutes"
                    style={inputStyle}
                    type="number"
                    min="0"
                    max="1440"
                    value={form.forMinutes}
                    onChange={(e) => setForm((f) => ({ ...f, forMinutes: e.target.value }))}
                  />
                </div>
              ) : (
                <div>
                  <label style={labelStyle}>Comparison window (min)</label>
                  <input
                    style={inputStyle}
                    type="number"
                    min="1"
                    value={form.comparisonWindow}
                    onChange={(e) => setForm((f) => ({ ...f, comparisonWindow: e.target.value }))}
                  />
                </div>
              )}
              <div>
                <label style={labelStyle}>Cooldown (min)</label>
                <input
                  style={inputStyle}
                  type="number"
                  min="1"
                  value={form.cooldownMinutes}
                  onChange={(e) => setForm((f) => ({ ...f, cooldownMinutes: e.target.value }))}
                />
              </div>
            </div>

            {/* Notifications */}
            <div>
              <label style={labelStyle}>Webhook URL</label>
              <input
                style={inputStyle}
                type="url"
                placeholder="https://hooks.example.com/..."
                value={form.webhookUrl}
                onChange={(e) => setForm((f) => ({ ...f, webhookUrl: e.target.value }))}
              />
            </div>
            <div>
              <label style={labelStyle}>Email</label>
              <input
                style={inputStyle}
                type="email"
                placeholder="ops@example.com"
                value={form.email}
                onChange={(e) => setForm((f) => ({ ...f, email: e.target.value }))}
              />
            </div>

            {/* Enabled toggle */}
            <label
              style={{ display: 'flex', alignItems: 'center', gap: '0.625rem', cursor: 'pointer', fontSize: '0.875rem' }}
            >
              <input
                type="checkbox"
                checked={form.enabled}
                onChange={(e) => setForm((f) => ({ ...f, enabled: e.target.checked }))}
              />
              Enable alert immediately
            </label>
          </div>

          {error && (
            <p style={{ color: '#f87171', fontSize: '0.875rem', marginTop: '0.75rem' }}>{error}</p>
          )}

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '0.5rem', marginTop: '1.25rem' }}>
            <button type="button" className="btn" onClick={onClose}>Cancel</button>
            <button type="submit" className="btn btn-primary" disabled={saving}>
              {saving ? 'Saving…' : editing ? 'Save changes' : 'Create alert'}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
