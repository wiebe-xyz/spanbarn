import { useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useIambarnSession, iambarnLogout, useIambarnProfile, type IambarnProfile } from '../api/iambarnWidget'
import { isOIDCSession } from '../api/clientConfig'
import { IambarnProfileModal } from './IambarnProfileModal'

/** The name shown next to the avatar. */
export function accountLabel(profile: IambarnProfile | null): string {
  return profile?.name || profile?.email || 'Account'
}

/**
 * Session, profile and logout shared by the sidebar and the phone More menu.
 * `onAction` runs before the profile opens and before logout, so the phone menu can close.
 * `modal` is the profile dialog while it is open. Render it outside anything that unmounts on `onAction`.
 */
export function useAccount(onAction?: () => void) {
  const session = useIambarnSession()
  const oidc = isOIDCSession()
  const profile = useIambarnProfile()
  const navigate = useNavigate()
  const [profileOpen, setProfileOpen] = useState(false)
  const triggerRef = useRef<HTMLButtonElement>(null)

  const logout = async () => {
    setProfileOpen(false)
    onAction?.()
    await iambarnLogout(session, () => navigate('/login?logged_out=1', { replace: true }))
  }
  const openProfile = () => {
    onAction?.()
    setProfileOpen(true)
  }
  const modal = profileOpen && oidc ? (
    <IambarnProfileModal
      issuer={session?.issuer ?? ''}
      proxyUrl={session?.proxyUrl ?? ''}
      triggerRef={triggerRef}
      onClose={() => setProfileOpen(false)}
      onLogout={logout}
    />
  ) : null

  return { oidc, profile, triggerRef, openProfile, logout, modal }
}
