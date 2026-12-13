import { lazy, type ComponentType, type LazyExoticComponent } from 'react'

type Page = LazyExoticComponent<ComponentType>

// Route-level code splitting: each page becomes its own chunk so initial
// load only ships React + shell + the page you actually opened, instead of
// the entire dashboard. Pages export named components, so unwrap them here.
function lazyPage<K extends string>(
  load: () => Promise<Record<K, ComponentType>>,
  name: K,
): Page {
  return lazy(() => load().then(m => ({ default: m[name] })))
}

export const LoginPage = lazyPage(() => import('./pages/LoginPage'), 'LoginPage')

type PageRoute = { index: true; page: Page } | { path: string; page: Page }

/** The pages inside the signed-in layout, as paths relative to "/". */
export const pageRoutes: PageRoute[] = [
  { index: true, page: lazyPage(() => import('./pages/DashboardPage'), 'DashboardPage') },
  { path: 'services', page: lazyPage(() => import('./pages/ServicesPage'), 'ServicesPage') },
  { path: 'services/:service', page: lazyPage(() => import('./pages/OperationsPage'), 'OperationsPage') },
  { path: 'services/:service/operations/:operation', page: lazyPage(() => import('./pages/OperationDetailPage'), 'OperationDetailPage') },
  { path: 'traces', page: lazyPage(() => import('./pages/TracesPage'), 'TracesPage') },
  { path: 'trace-health', page: lazyPage(() => import('./pages/TraceHealthPage'), 'TraceHealthPage') },
  { path: 'attributes', page: lazyPage(() => import('./pages/AttributesPage'), 'AttributesPage') },
  { path: 'calculated-fields', page: lazyPage(() => import('./pages/CalculatedFieldsPage'), 'CalculatedFieldsPage') },
  { path: 'heatmap', page: lazyPage(() => import('./pages/HeatmapPage'), 'HeatmapPage') },
  { path: 'compare', page: lazyPage(() => import('./pages/ComparePage'), 'ComparePage') },
  { path: 'analyze', page: lazyPage(() => import('./pages/AnalyzePage'), 'AnalyzePage') },
  { path: 'boards', page: lazyPage(() => import('./pages/BoardsPage'), 'BoardsPage') },
  { path: 'boards/:id', page: lazyPage(() => import('./pages/BoardPage'), 'BoardPage') },
  { path: 'traces/:traceId', page: lazyPage(() => import('./pages/TraceDetailPage'), 'TraceDetailPage') },
  { path: 'dependencies', page: lazyPage(() => import('./pages/DependenciesPage'), 'DependenciesPage') },
  { path: 'service-map', page: lazyPage(() => import('./pages/ServiceMapPage'), 'ServiceMapPage') },
  { path: 'logs', page: lazyPage(() => import('./pages/LogsPage'), 'LogsPage') },
  { path: 'live', page: lazyPage(() => import('./pages/LiveTailPage'), 'LiveTailPage') },
  { path: 'database', page: lazyPage(() => import('./pages/DatabasePage'), 'DatabasePage') },
  { path: 'database/detail', page: lazyPage(() => import('./pages/DatabaseQueryDetailPage'), 'DatabaseQueryDetailPage') },
  { path: 'prompts', page: lazyPage(() => import('./pages/PromptsPage'), 'PromptsPage') },
  { path: 'prompts/:name', page: lazyPage(() => import('./pages/PromptDetailPage'), 'PromptDetailPage') },
  { path: 'pages', page: lazyPage(() => import('./pages/PagesPage'), 'PagesPage') },
  { path: 'pages/:page', page: lazyPage(() => import('./pages/PageDetailPage'), 'PageDetailPage') },
  { path: 'alerts', page: lazyPage(() => import('./pages/AlertsPage'), 'AlertsPage') },
  { path: 'slos', page: lazyPage(() => import('./pages/SlosPage'), 'SlosPage') },
  { path: 'metrics', page: lazyPage(() => import('./pages/MetricsPage'), 'MetricsPage') },
  { path: 'claude-code', page: lazyPage(() => import('./pages/ClaudeCodePage'), 'ClaudeCodePage') },
  { path: 'claude-code/:sessionId', page: lazyPage(() => import('./pages/ClaudeSessionPage'), 'ClaudeSessionPage') },
  { path: 'settings', page: lazyPage(() => import('./pages/SettingsPage'), 'SettingsPage') },
  { path: 'account', page: lazyPage(() => import('./pages/ProfilePage'), 'ProfilePage') },
]
