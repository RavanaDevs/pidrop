import { api, ApiError } from './api'

/** Web Push needs a service worker, the Push API and notifications. */
export function pushSupported(): boolean {
  return 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
}

/** VAPID keys travel as unpadded base64url; the Push API wants bytes. */
export function base64UrlToBytes(value: string): Uint8Array<ArrayBuffer> {
  const padded = value + '='.repeat((4 - (value.length % 4)) % 4)
  const binary = atob(padded.replace(/-/g, '+').replace(/_/g, '/'))
  const out = new Uint8Array(new ArrayBuffer(binary.length))
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i)
  return out
}

/**
 * Asks for permission, subscribes this browser, and gives the subscription
 * to the server. Must run from a tap: browsers only show the permission
 * prompt in response to one.
 */
export async function enablePush(): Promise<void> {
  const { key } = await api.pushKey()
  const permission = await Notification.requestPermission()
  if (permission !== 'granted') {
    throw new ApiError(
      0,
      'notifications_blocked',
      'Notifications are blocked. Allow them for PiDrop in the browser or system settings.',
    )
  }
  const reg = await navigator.serviceWorker.ready
  let sub = await reg.pushManager.getSubscription()
  if (sub) {
    // A subscription made with other server keys cannot be reused.
    const current = sub.options.applicationServerKey
    const want = base64UrlToBytes(key)
    const same = current && new Uint8Array(current).every((b, i) => b === want[i])
    if (!same) {
      await sub.unsubscribe()
      sub = null
    }
  }
  sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: base64UrlToBytes(key) })
  await api.pushSubscribe(sub.toJSON())
}

export async function disablePush(): Promise<void> {
  const reg = await navigator.serviceWorker.ready
  await (await reg.pushManager.getSubscription())?.unsubscribe()
  await api.pushUnsubscribe()
}
