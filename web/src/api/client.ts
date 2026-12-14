import { dashboardApi } from './dashboard'
import { logsApi } from './logs'
import { metricsApi } from './metrics'
import { settingsApi } from './settings'
import { tracesApi } from './traces'

export { ApiError, fetchJSON } from './http'

/**
 * The one API object the pages import. Each area lives in its own file and
 * builds its URLs with the helpers in qs.ts; the fetch core is in http.ts.
 * Pages and tests keep importing `api`, `fetchJSON` and `ApiError` from here.
 */
export const api = {
  ...dashboardApi,
  ...tracesApi,
  ...metricsApi,
  ...logsApi,
  ...settingsApi,
}
