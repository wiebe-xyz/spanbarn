type QsValue = string | number | undefined

/** Query-string values: a scalar is left out when undefined or empty; an array repeats its key once per value. */
type QsParams = Record<string, QsValue | readonly string[]>

export function qs(params: QsParams): string {
  const parts: string[] = []
  for (const [k, v] of Object.entries(params)) {
    if (Array.isArray(v)) {
      for (const item of v as readonly string[]) parts.push(`${k}=${encodeURIComponent(item)}`)
    } else if (v !== undefined && v !== '') {
      parts.push(`${k}=${encodeURIComponent(String(v))}`)
    }
  }
  return parts.length === 0 ? '' : '?' + parts.join('&')
}

/** A helper that reads or writes one project's data refuses to run without that project, so a missing id fails loudly and never falls back to project 1. */
export function requireProjectId(projectId: number, what: string): number {
  if (!Number.isInteger(projectId) || projectId <= 0) {
    throw new Error(`${what} needs a project id, got ${String(projectId)}`)
  }
  return projectId
}

/** label[key]=value filters for qs: one entry per label, keeping empty values. */
export function labelParams(labels: Record<string, string> | undefined): Record<string, string[]> {
  return Object.fromEntries(
    Object.entries(labels ?? {}).map(([k, v]) => [`label[${encodeURIComponent(k)}]`, [v]]),
  )
}

/** camelCase field name to the snake_case query key. */
function snakeKey(field: string): string {
  return field.replace(/[A-Z]/g, (c) => `_${c.toLowerCase()}`)
}

/**
 * The query string for a scope object. `keys` lists the fields to send, in order, each as its
 * snake_case name; fields in `zeroless` are left out when 0 or empty; `extra` is appended as given.
 */
export function scopeQs<S extends object>(
  scope: S,
  keys: ReadonlyArray<keyof S & string>,
  opts: { zeroless?: ReadonlyArray<keyof S & string>; extra?: QsParams } = {},
): string {
  const params: QsParams = {}
  for (const k of keys) {
    const v = scope[k] as QsValue | readonly string[]
    params[snakeKey(k)] = opts.zeroless?.includes(k) && !v ? undefined : v
  }
  return qs({ ...params, ...opts.extra })
}
