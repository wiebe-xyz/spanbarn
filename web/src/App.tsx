import { Suspense } from 'react'
import { BrowserRouter, Routes, Route, Navigate } from 'react-router-dom'
import { DashboardLayout } from './components/DashboardLayout'
import { AuthGate } from './components/AuthGate'
import { TimeRangeProvider } from './contexts/TimeRangeContext'
import { LoginPage, pageRoutes } from './routes'

function App() {
  return (
    <BrowserRouter>
      <TimeRangeProvider>
        <Suspense fallback={<div style={{ padding: 24, color: '#9ca3af' }}>Loading…</div>}>
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/" element={<AuthGate><DashboardLayout /></AuthGate>}>
              {pageRoutes.map(route =>
                'index' in route
                  ? <Route key="index" index element={<route.page />} />
                  : <Route key={route.path} path={route.path} element={<route.page />} />,
              )}
              {/* Back-compat: the account page used to live at /profile. */}
              <Route path="profile" element={<Navigate to="/account" replace />} />
            </Route>
          </Routes>
        </Suspense>
      </TimeRangeProvider>
    </BrowserRouter>
  )
}

export default App
