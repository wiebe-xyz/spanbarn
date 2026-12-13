import type { CSSProperties, ReactElement } from 'react'
import { LogOut } from 'lucide-react'
import type { IambarnProfile } from '../api/iambarnWidget'
import { accountLabel, useAccount } from './useAccount'

/** Avatar sizes of the sidebar chip and of the phone More menu row. */
const AVATAR_SIZES = {
  sidebar: { px: 28, fontSize: 12 },
  menu: { px: 24, fontSize: 11 },
}

/** The profile picture, or the first letter of the name or email when there is none. */
export function AccountAvatar({ profile, variant }: { profile: IambarnProfile | null; variant: keyof typeof AVATAR_SIZES }): ReactElement {
  const size = AVATAR_SIZES[variant]
  if (profile?.picture) {
    return (
      <img
        src={profile.picture}
        alt=""
        style={{ width: size.px, height: size.px, borderRadius: '50%', objectFit: 'cover', flexShrink: 0 }}
        onError={(e) => { (e.currentTarget as HTMLImageElement).style.display = 'none' }}
      />
    )
  }
  return (
    <div
      style={{
        width: size.px, height: size.px, borderRadius: '50%', background: 'var(--accent)', color: '#fff',
        display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: size.fontSize, fontWeight: 600, flexShrink: 0,
      }}
    >
      {(profile?.name || profile?.email || '?')[0].toUpperCase()}
    </div>
  )
}

const chipStyle: CSSProperties = {
  width: '100%',
  background: 'transparent',
  border: 'none',
  color: 'var(--text-muted)',
}

/** The sidebar footer: the account chip for an OIDC session, a Logout button otherwise. */
export function AccountMenu(): ReactElement {
  const { oidc, profile, triggerRef, openProfile, logout, modal } = useAccount()

  return (
    <>
      <div style={{ padding: '0.75rem 0.5rem', borderTop: '1px solid var(--border)' }}>
        {oidc ? (
          <button
            ref={triggerRef}
            onClick={openProfile}
            className="btn"
            style={{ ...chipStyle, justifyContent: 'flex-start', gap: '0.625rem' }}
          >
            {/* SpanBarn-owned chip fed by the profile cookie — never blanks out. */}
            <AccountAvatar profile={profile} variant="sidebar" />
            <span style={{ fontSize: '0.875rem', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
              {accountLabel(profile)}
            </span>
          </button>
        ) : (
          <button onClick={logout} className="btn" style={{ ...chipStyle, justifyContent: 'center' }}>
            <LogOut size={16} />
            Logout
          </button>
        )}
      </div>
      {modal}
    </>
  )
}
