// Lightweight first-party behaviour tracking. It never blocks a purchase and
// never sends names, emails, phone numbers, or a full referrer query string.

const SESSION_KEY = 'golearn.analytics.session'
const ACQUISITION_KEY = 'golearn.analytics.acquisition'
const CONSENT_KEY = 'golearn.analytics.consent'

type Acquisition = {
  referrer: string
  utm_source: string
  utm_medium: string
  utm_campaign: string
  device: string
}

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

function cleanReferrer(): string {
  if (!document.referrer) return ''
  try {
    const url = new URL(document.referrer)
    if (url.origin === window.location.origin) return ''
    return `${url.origin}${url.pathname}`.slice(0, 500)
  } catch {
    return ''
  }
}

function deviceType(): string {
  const width = window.innerWidth || 0
  const ua = navigator.userAgent || ''
  const touch = navigator.maxTouchPoints > 0
  if (/iPad|Tablet|PlayBook|Silk/i.test(ua) || (touch && width >= 768)) {
    return 'tablet'
  }
  if (/Mobi|Android|iPhone/i.test(ua) || width < 768) return 'mobile'
  return 'desktop'
}

// First-touch attribution for the session: later internal navigation must not
// overwrite where the visitor actually came from.
function acquisition(): Acquisition {
  try {
    const cached = sessionStorage.getItem(ACQUISITION_KEY)
    if (cached) return JSON.parse(cached) as Acquisition
  } catch {
    // Fall through and rebuild.
  }

  const params = new URLSearchParams(window.location.search)
  const value: Acquisition = {
    referrer: cleanReferrer(),
    utm_source: (params.get('utm_source') ?? '').slice(0, 100),
    utm_medium: (params.get('utm_medium') ?? '').slice(0, 100),
    utm_campaign: (params.get('utm_campaign') ?? '').slice(0, 100),
    device: deviceType(),
  }
  try {
    sessionStorage.setItem(ACQUISITION_KEY, JSON.stringify(value))
  } catch {
    // Storage can be disabled; attribution is best-effort.
  }
  return value
}

function consentVersion(): string {
  try {
    return (localStorage.getItem(CONSENT_KEY) ?? '').slice(0, 20)
  } catch {
    return ''
  }
}

export function track(
  event: string,
  properties: Record<string, unknown> = {}
): void {
  const context = acquisition()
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
        ...context,
        consent_version: consentVersion(),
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
