/// <reference lib="webworker" />
import { clientsClaim } from 'workbox-core'
import { cleanupOutdatedCaches, createHandlerBoundToURL, precacheAndRoute } from 'workbox-precaching'
import { NavigationRoute, registerRoute } from 'workbox-routing'
import { saveShare, shareText } from './lib/share'

declare let self: ServiceWorkerGlobalScope

const field = (v: FormDataEntryValue | null) => (typeof v === 'string' ? v : null)

/**
 * The share menu on Windows and Android POSTs here (see share_target in
 * the manifest). Keep the files, then open the app on its "Send to" sheet,
 * so the person only has to pick a device.
 */
async function receiveShare(request: Request): Promise<Response> {
  try {
    const form = await request.formData()
    const files = form.getAll('files').filter((v): v is File => v instanceof File && v.name !== '')
    const text = shareText({ title: field(form.get('title')), text: field(form.get('text')), url: field(form.get('url')) })
    const id = crypto.randomUUID()
    await saveShare({ id, files, text, createdAt: Date.now() })
    return Response.redirect(`/?share=${id}`, 303)
  } catch {
    return Response.redirect('/?share=failed', 303)
  }
}

// Registered before Workbox's routes so it sees the POST first.
self.addEventListener('fetch', (event) => {
  const url = new URL(event.request.url)
  if (event.request.method === 'POST' && url.origin === self.location.origin && url.pathname === '/share') {
    event.respondWith(receiveShare(event.request))
  }
})

interface PushPayload {
  title?: string
  body?: string
  transferId?: string
  tag?: string
}

// A drop arrived (or was delivered, or a device wants to join) while the
// app was closed. The server only pushes when the app has no open
// connection, so always show it.
self.addEventListener('push', (event) => {
  let m: PushPayload
  try {
    m = (event.data?.json() as PushPayload | undefined) ?? {}
  } catch {
    m = { body: event.data?.text() }
  }
  event.waitUntil(
    self.registration.showNotification(m.title ?? 'PiDrop', {
      body: m.body,
      tag: m.tag,
      icon: '/pwa-192x192.png',
      badge: '/pwa-64x64.png',
      data: { transferId: m.transferId },
    }),
  )
})

// Tapping the notification opens PiDrop on that drop: an open window is
// focused and told which drop, otherwise a new one opens at /?open=<id>.
self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const transferId = (event.notification.data as { transferId?: string } | null)?.transferId
  event.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
      const open = windows[0]
      if (open) {
        await open.focus()
        if (transferId) open.postMessage({ type: 'open', transferId })
        return
      }
      await self.clients.openWindow(transferId ? `/?open=${encodeURIComponent(transferId)}` : '/')
    })(),
  )
})

// New versions take over at once; the app is small and has no migrations.
void self.skipWaiting()
clientsClaim()

// The app shell opens instantly from the cache. API calls, uploads,
// downloads and the WebSocket always go to the network.
cleanupOutdatedCaches()
precacheAndRoute(self.__WB_MANIFEST)
registerRoute(
  new NavigationRoute(createHandlerBoundToURL('/index.html'), {
    denylist: [/^\/api\//, /^\/ws/, /^\/healthz/, /^\/share/],
  }),
)
