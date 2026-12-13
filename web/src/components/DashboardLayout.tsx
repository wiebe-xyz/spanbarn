import type { ReactElement } from 'react'
import { NavLink, Outlet } from 'react-router-dom'
import { Activity } from 'lucide-react'
import { AccountMenu } from './AccountMenu'
import { MobileTabBar } from './MobileTabBar'
import { PWAInstallBanner } from './PWAInstallBanner'
import { usePrefetchAdjacent } from './usePrefetchAdjacent'
import { navManifest } from '../navManifest'
import { EnvironmentSelect } from './EnvironmentSelect'
import { useEnvironment } from '../environment'

export function DashboardLayout(): ReactElement {
  const environment = useEnvironment()
  usePrefetchAdjacent()

  return (
    <div className="dashboard-layout" style={{ display: 'flex', minHeight: '100vh' }}>
      {/* Sidebar — hidden on mobile via CSS */}
      <aside
        className="sidebar"
        style={{
          width: 220,
          background: 'var(--surface)',
          borderRight: '1px solid var(--border)',
          display: 'flex',
          flexDirection: 'column',
          flexShrink: 0,
        }}
      >
        {/* Logo */}
        <div
          style={{
            padding: '1.25rem 1rem',
            borderBottom: '1px solid var(--border)',
            display: 'flex',
            alignItems: 'center',
            gap: '0.5rem',
          }}
        >
          <Activity size={22} color="var(--accent)" />
          <span style={{ fontSize: '1.125rem', fontWeight: 700 }}>
            Span<span style={{ color: 'var(--accent)' }}>Barn</span>
          </span>
        </div>

        <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--border)' }}>
          <EnvironmentSelect />
        </div>

        {/* Navigation */}
        <nav style={{ flex: 1, padding: '0.75rem 0.5rem' }}>
          {navManifest.map(({ to, icon: Icon, label }) => (
            <NavLink
              key={to}
              to={to}
              end={to === '/'}
              style={({ isActive }) => ({
                display: 'flex',
                alignItems: 'center',
                gap: '0.625rem',
                padding: '0.625rem 0.75rem',
                borderRadius: '0.5rem',
                fontSize: '0.875rem',
                fontWeight: 500,
                color: isActive ? 'var(--text)' : 'var(--text-muted)',
                background: isActive ? 'var(--surface-hover)' : 'transparent',
                textDecoration: 'none',
                marginBottom: '0.125rem',
                transition: 'background 0.15s, color 0.15s',
              })}
            >
              <Icon size={18} />
              {label}
            </NavLink>
          ))}
        </nav>

        <AccountMenu />
      </aside>

      {/* Main content */}
      <main className="main-content" style={{ flex: 1, padding: '1.5rem 2rem', overflowY: 'auto' }}>
        {/* Keyed by environment so a changed selection refetches every page. */}
        <Outlet key={environment} />
      </main>

      {/* Mobile tab bar — shown on mobile via CSS */}
      <MobileTabBar />
      <PWAInstallBanner />
    </div>
  )
}
