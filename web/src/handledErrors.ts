// Errors a part of the app has caught and dealt with. A script outside the app
// can hold the same request in a branch of its own that nothing handles; the
// browser then raises an unhandled rejection carrying the same object (SPA-76).
const handled = new WeakSet<object>()

export function markHandled(err: unknown): void {
  if (typeof err === 'object' && err !== null) handled.add(err)
}

export function wasHandled(err: unknown): boolean {
  return typeof err === 'object' && err !== null && handled.has(err)
}
