import { useState, useEffect, useCallback, type ReactElement } from 'react'
import { fetchJSON } from '../api/client'
import { ActiveProjectsCard } from '../components/settings/ActiveProjectsCard'
import { PendingProjectsCard } from '../components/settings/PendingProjectsCard'
import { PerProjectRetentionPanel } from '../components/settings/PerProjectRetentionPanel'
import { QuickSetupCard } from '../components/settings/QuickSetupCard'
import { RetentionSettingsPanel } from '../components/settings/RetentionSettingsPanel'
import { SamplingSettingsPanel } from '../components/settings/SamplingSettingsPanel'
import { SystemHealthPanel } from '../components/settings/SystemHealthPanel'
import type { Project, ProjectStats } from '../components/settings/types'

export function SettingsPage(): ReactElement {
  const [projects, setProjects] = useState<Project[]>([])
  const [statsMap, setStatsMap] = useState<Record<number, ProjectStats>>({})
  const [loading, setLoading] = useState(true)
  const [approvingProject, setApprovingProject] = useState<number | null>(null)
  const [rejectingProject, setRejectingProject] = useState<number | null>(null)
  const [error, setError] = useState('')

  const fetchProjects = useCallback(async () => {
    try {
      const [data, stats] = await Promise.all([
        fetchJSON<Project[]>('/api/v1/projects'),
        fetchJSON<ProjectStats[]>('/api/v1/projects/stats').catch(() => [] as ProjectStats[]),
      ])
      setProjects(data ?? [])
      const map: Record<number, ProjectStats> = {}
      for (const s of stats ?? []) map[s.projectId] = s
      setStatsMap(map)
    } catch {
      setError('Failed to load projects')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- data fetching is a valid effect pattern
    void fetchProjects()
  }, [fetchProjects])

  const handleApprove = async (id: number) => {
    setApprovingProject(id)
    try {
      await fetchJSON<Project>(`/api/v1/projects/${id}/approve`, { method: 'POST' })
      await fetchProjects()
    } catch (e) {
      setError(String(e))
    } finally {
      setApprovingProject(null)
    }
  }

  const handleReject = async (id: number) => {
    setRejectingProject(id)
    try {
      await fetchJSON(`/api/v1/projects/${id}`, { method: 'DELETE' })
      await fetchProjects()
    } catch (e) {
      setError(String(e))
    } finally {
      setRejectingProject(null)
    }
  }

  if (loading) {
    return (
      <div>
        <h2 style={{ fontSize: '1.25rem', fontWeight: 700, marginBottom: '1.5rem' }}>Settings</h2>
        <div className="skeleton" style={{ height: 200 }} />
      </div>
    )
  }

  return (
    <div>
      <h2 style={{ fontSize: '1.25rem', fontWeight: 700, marginBottom: '1.5rem' }}>Settings</h2>

      {error && (
        <div style={{ color: 'var(--error)', marginBottom: '1rem', fontSize: '0.875rem' }}>
          {error}
        </div>
      )}

      {/* System health + retention + sampling */}
      <SystemHealthPanel />
      <RetentionSettingsPanel />
      <PerProjectRetentionPanel />
      <SamplingSettingsPanel />

      <QuickSetupCard onCreated={fetchProjects} onError={setError} />
      <PendingProjectsCard
        projects={projects}
        approvingId={approvingProject}
        rejectingId={rejectingProject}
        onApprove={handleApprove}
        onReject={handleReject}
      />
      <ActiveProjectsCard projects={projects} statsMap={statsMap} />
    </div>
  )
}
