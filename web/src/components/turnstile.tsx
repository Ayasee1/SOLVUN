import {
  forwardRef,
  useEffect,
  useImperativeHandle,
  useRef,
} from 'react'

const SCRIPT_SRC =
  'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'

declare global {
  interface Window {
    turnstile?: {
      render: (
        container: HTMLElement,
        options: {
          sitekey: string
          action?: string
          theme?: 'auto' | 'light' | 'dark'
          callback?: (token: string) => void
          'expired-callback'?: () => void
          'timeout-callback'?: () => void
          'error-callback'?: () => void
        }
      ) => string | undefined
      reset: (widgetId?: string) => void
      remove: (widgetId?: string) => void
    }
  }
}

let scriptPromise: Promise<void> | null = null

function loadTurnstile(): Promise<void> {
  if (window.turnstile) return Promise.resolve()
  if (scriptPromise) return scriptPromise

  scriptPromise = new Promise((resolve, reject) => {
    const existing = document.querySelector<HTMLScriptElement>(
      'script[data-turnstile]'
    )
    if (existing) {
      existing.addEventListener('load', () => resolve(), { once: true })
      existing.addEventListener(
        'error',
        () => reject(new Error('Turnstile script failed to load')),
        { once: true }
      )
      return
    }

    const script = document.createElement('script')
    script.src = SCRIPT_SRC
    script.async = true
    script.defer = true
    script.dataset.turnstile = 'true'
    script.onload = () => resolve()
    script.onerror = () => {
      scriptPromise = null
      reject(new Error('Turnstile script failed to load'))
    }
    document.head.appendChild(script)
  })

  return scriptPromise
}

export type TurnstileHandle = {
  reset: () => void
}

type Props = {
  siteKey: string
  action: string
  onToken: (token: string) => void
  onError?: () => void
}

// Turnstile renders one widget and reports its token. Tokens are single-use,
// so reset() clears the token and asks Cloudflare for a new one.
export const Turnstile = forwardRef<TurnstileHandle, Props>(function Turnstile(
  { siteKey, action, onToken, onError },
  ref
) {
  const containerRef = useRef<HTMLDivElement>(null)
  const widgetId = useRef<string | null>(null)
  const onTokenRef = useRef(onToken)
  const onErrorRef = useRef(onError)
  onTokenRef.current = onToken
  onErrorRef.current = onError

  useImperativeHandle(
    ref,
    () => ({
      reset: () => {
        onTokenRef.current('')
        if (widgetId.current && window.turnstile) {
          window.turnstile.reset(widgetId.current)
        }
      },
    }),
    []
  )

  useEffect(() => {
    if (!siteKey) return
    let cancelled = false

    loadTurnstile()
      .then(() => {
        if (cancelled || !containerRef.current || !window.turnstile) return
        widgetId.current = window.turnstile.render(containerRef.current, {
          sitekey: siteKey,
          action,
          theme: 'auto',
          callback: (token) => onTokenRef.current(token),
          'expired-callback': () => onTokenRef.current(''),
          'timeout-callback': () => onTokenRef.current(''),
          'error-callback': () => {
            onTokenRef.current('')
            onErrorRef.current?.()
          },
        }) ?? null
      })
      .catch(() => {
        if (!cancelled) {
          onTokenRef.current('')
          onErrorRef.current?.()
        }
      })

    return () => {
      cancelled = true
      if (widgetId.current && window.turnstile) {
        window.turnstile.remove(widgetId.current)
        widgetId.current = null
      }
    }
  }, [siteKey, action])

  return <div ref={containerRef} className='min-h-[65px]' />
})
