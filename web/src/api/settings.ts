import type { Board, BoardSettings, NewPanel, PanelView, Release, Alert, HealthResponse } from './types'
import { fetchJSON } from './http'
import { qs } from './qs'

/** Session, projects, boards, releases and alerts: what the signed-in user configures. */
export const settingsApi = {
  /** The session check. A signed-out caller gets the 401 redirect from fetchJSON. */
  getMe: () => fetchJSON<{ display_name: string; auth_method?: string }>('/api/v1/me'),

  login: (username: string, password: string) =>
    fetchJSON<{ username: string }>('/api/v1/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  logout: () =>
    fetchJSON<{ status: string; logout_url?: string }>('/api/v1/logout', {
      method: 'POST',
    }),

  listBoards: (projectId: number) =>
    fetchJSON<Board[]>(`/api/v1/boards${qs({ project_id: projectId })}`),

  getBoard: (id: number) => fetchJSON<Board>(`/api/v1/boards/${id}`),

  createBoard: (projectId: number, name: string, timeRange = '24h', refreshSeconds = 0) =>
    fetchJSON<{ id: number }>('/api/v1/boards', {
      method: 'POST',
      body: JSON.stringify({ projectId, name, timeRange, refreshSeconds }),
    }),

  updateBoard: (id: number, settings: BoardSettings) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${id}`, { method: 'PUT', body: JSON.stringify(settings) }),

  deleteBoard: (id: number) => fetchJSON<{ status: string }>(`/api/v1/boards/${id}`, { method: 'DELETE' }),

  addPanel: (boardId: number, panel: NewPanel) =>
    fetchJSON<{ id: number }>(`/api/v1/boards/${boardId}/panels`, { method: 'POST', body: JSON.stringify(panel) }),

  updatePanel: (boardId: number, panelId: number, title: string, view: PanelView) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${boardId}/panels/${panelId}`, {
      method: 'PUT',
      body: JSON.stringify({ title, view }),
    }),

  deletePanel: (boardId: number, panelId: number) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${boardId}/panels/${panelId}`, { method: 'DELETE' }),

  reorderPanels: (boardId: number, panelIds: number[]) =>
    fetchJSON<{ status: string }>(`/api/v1/boards/${boardId}/panels/order`, {
      method: 'PUT',
      body: JSON.stringify({ panelIds }),
    }),

  listReleases: (projectId: number, from: string, to: string) =>
    fetchJSON<Release[]>(`/api/v1/releases${qs({ project_id: projectId, from, to })}`),

  createRelease: (projectId: number, version: string) =>
    fetchJSON<{ id: number }>('/api/v1/releases', { method: 'POST', body: JSON.stringify({ projectId, version }) }),

  getHealth: () => fetchJSON<HealthResponse>('/api/v1/health'),


  listAlerts: (projectId = 0) =>
    fetchJSON<Alert[]>(`/api/v1/alerts${qs({ project_id: projectId || undefined })}`),

  listProjects: () =>
    fetchJSON<{ id: number; slug: string; name: string; status: string }[]>('/api/v1/projects'),

  createAlert: (alert: Omit<Alert, 'id' | 'createdAt' | 'lastTriggeredAt'>) =>
    fetchJSON<Alert>('/api/v1/alerts', {
      method: 'POST',
      body: JSON.stringify(alert),
    }),

  updateAlert: (id: number, alert: Omit<Alert, 'id' | 'createdAt' | 'lastTriggeredAt'>) =>
    fetchJSON<{ status: string }>(`/api/v1/alerts/${id}`, {
      method: 'PUT',
      body: JSON.stringify(alert),
    }),

  deleteAlert: (id: number) =>
    fetchJSON<{ status: string }>(`/api/v1/alerts/${id}`, { method: 'DELETE' }),

}
