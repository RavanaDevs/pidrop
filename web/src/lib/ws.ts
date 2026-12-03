import { useLive } from '../state/live'
import { api, ApiError } from './api'

export type LiveHandler = (type: string, data: unknown) => void

const backoff = [500, 1000, 2000, 5000, 10000]

/**
 * Keeps one WebSocket open to the server, reconnecting with backoff, at
 * once when the network comes back, and when the app returns to the
 * foreground. Calls onUnpaired if the server no longer knows this device.
 * Returns a function that closes it for good.
 */
export function connectLive(onMessage: LiveHandler, onUnpaired: () => void): () => void {
  let ws: WebSocket | null = null
  let stopped = false
  let attempt = 0
  let timer: ReturnType<typeof setTimeout> | undefined

  const open = () => {
    if (stopped || ws) return
    const scheme = location.protocol === 'https:' ? 'wss' : 'ws'
    const sock = new WebSocket(`${scheme}://${location.host}/ws`)
    ws = sock
    sock.onopen = () => {
      attempt = 0
      useLive.getState().setConnected(true)
      sock.send(JSON.stringify({ type: 'hello', data: { version: 1, state: document.visibilityState } }))
      onMessage('connected', null)
    }
    sock.onmessage = (ev) => {
      try {
        const m = JSON.parse(ev.data as string) as { type: string; data: unknown }
        onMessage(m.type, m.data)
      } catch {
        // Ignore anything that isn't a PiDrop message.
      }
    }
    sock.onclose = () => {
      ws = null
      useLive.getState().setConnected(false)
      if (stopped) return
      // A revoked device is disconnected and then refused; tell it apart
      // from a network problem before trying again.
      api.me().then(
        () => schedule(),
        (err: unknown) => (err instanceof ApiError && err.status === 401 ? onUnpaired() : schedule()),
      )
    }
  }

  const schedule = () => {
    if (stopped) return
    clearTimeout(timer)
    timer = setTimeout(open, backoff[Math.min(attempt++, backoff.length - 1)])
  }

  const wake = () => {
    if (stopped || ws) return
    clearTimeout(timer)
    open()
  }
  const onVisible = () => document.visibilityState === 'visible' && wake()

  window.addEventListener('online', wake)
  document.addEventListener('visibilitychange', onVisible)
  open()

  return () => {
    stopped = true
    clearTimeout(timer)
    window.removeEventListener('online', wake)
    document.removeEventListener('visibilitychange', onVisible)
    ws?.close(1000)
  }
}
