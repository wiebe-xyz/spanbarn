// Fixed messages for the codes the server puts in /login?error=<code>. Any other
// value, and any text a URL carries, gets the general message. Nothing from the
// URL or the identity provider is ever shown.
const messages: Record<string, string> = {
  expired: 'Your sign-in took too long or was opened twice. Sign in again to continue.',
  failed: 'Sign-in did not complete. Sign in again to continue.',
  unavailable: 'Sign-in is not available right now. Try again in a moment.',
  access_denied: "You're signed in to IamBarn, but that account doesn't have access to SpanBarn. Switch account in IamBarn, then sign in again.",
}

export const generalSigninError = 'Sign-in did not complete. Sign in again to continue.'

export function signinErrorMessage(code: string): string {
  return Object.prototype.hasOwnProperty.call(messages, code) ? messages[code] : generalSigninError
}
