// Lightweight first-party behaviour tracking. It never blocks a purchase and
// never sends names, emails, or phone numbers.

const SESSION_KEY = 'golearn.analytics.session'

export function analyticsSessionID(): string {
  try {
    const existing = sessionStorage.getItem(SESSION_KEY)
    if (existing) return existing
    const id =
      typeof crypto !== 'undefined' && 'randomUUID' in crypto
        ? crypto.randomUUID()
        : `anon-${Date.now()}-${Math.random().toString(16).slice(2)}`
    sessionStorage.setItem(SESSION_KEY, id)
    return id
  } catch {
    return `anon-${Date.now()}-${Math.random().toString(16).slice(2)}`
  }
}

export function track(
  event: string,
  properties: Record<string, unknown> = {}
): void {
  const payload = JSON.stringify({
    events: [
      {
        event,
        session_id: analyticsSessionID(),
        path: window.location.pathname,
        properties,
        idempotency_key: `${event}-${Date.now()}-${Math.random()
          .toString(16)
          .slice(2)}`,
      },
    ],
  })

  try {
    void fetch('/api/events', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: payload,
      keepalive: true,
    }).catch(() => {
      // Analytics is best-effort.
    })
  } catch {
    // Analytics is best-effort.
  }
}
