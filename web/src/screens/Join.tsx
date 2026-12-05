import { useQuery } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent } from 'react'
import { Button, Card } from '../components/ui'
import { api, ApiError } from '../lib/api'
import { defaultDeviceName, detectPlatform } from '../lib/format'
import type { Route } from '../lib/route'
import type { Device } from '../lib/types'

interface PendingRequest {
  id: string
  code: string
}

const copy = {
  setup: {
    title: 'Set up PiDrop',
    lead: 'This becomes your first device. You’ll add your other devices from here.',
    action: 'Make this my first device',
  },
  invite: { title: 'Join PiDrop', lead: 'You were invited from one of your devices.', action: 'Join' },
  home: {
    title: 'Join PiDrop',
    lead: 'Name this device, then allow it from a device that’s already paired.',
    action: 'Ask to join',
  },
}

/** Pairing for a device without a cookie: setup link, invite, or request a code. */
export function Join({ route, onPaired }: { route: Route; onPaired: (d: Device) => void }) {
  const [platform] = useState(detectPlatform)
  const [name, setName] = useState(() => defaultDeviceName(platform))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [request, setRequest] = useState<PendingRequest | null>(null)
  const text = copy[route.kind]
  // While the owner has "Everyone for 10 minutes" on, a visitor can join as a guest.
  const visibility = useQuery({
    queryKey: ['visibility'],
    queryFn: api.visibility,
    enabled: route.kind === 'home',
    refetchInterval: 30_000,
  })
  const guestsWelcome = route.kind === 'home' && (visibility.data?.until ?? 0) > 0

  const joinAsGuest = async () => {
    setBusy(true)
    setError(null)
    try {
      onPaired((await api.joinGuest(name, platform)).device)
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'That didn’t work. Try again.')
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    if (!request) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout>
    const tick = async () => {
      try {
        const r = await api.pollPair(request.id)
        if (stopped) return
        if (r.status === 'approved' && r.device) return onPaired(r.device)
        if (r.status !== 'pending') {
          setRequest(null)
          setError(r.status === 'denied' ? 'This device wasn’t allowed to join.' : 'The request timed out. Ask again.')
          return
        }
      } catch {
        // Network blip: keep polling.
      }
      if (!stopped) timer = setTimeout(tick, 1500)
    }
    timer = setTimeout(tick, 1500)
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [request, onPaired])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      if (route.kind === 'setup') onPaired((await api.claimSetup(route.token, name, platform)).device)
      else if (route.kind === 'invite') onPaired((await api.claimInvite(route.token, name, platform)).device)
      else setRequest(await api.requestPair(name, platform))
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'That didn’t work. Try again.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center px-4 py-10">
      <h1 className="text-3xl font-bold tracking-tight">{text.title}</h1>
      <p className="mt-2 text-neutral-600 dark:text-neutral-400">{text.lead}</p>

      {request ? (
        <Card className="mt-6 text-center">
          <p className="text-neutral-600 dark:text-neutral-400">Your code</p>
          <p className="my-3 font-mono text-6xl font-semibold tracking-[0.3em]" aria-live="polite">
            {request.code}
          </p>
          <p className="text-neutral-600 dark:text-neutral-400">
            On a paired device, open PiDrop and tap <span className="font-medium">Allow</span> when you see this code.
          </p>
          <p className="mt-4 text-sm text-neutral-500">Waiting for approval</p>
        </Card>
      ) : (
        <form onSubmit={submit} className="mt-6 flex flex-col gap-3">
          <label className="text-sm font-medium" htmlFor="device-name">
            Device name
          </label>
          <input
            id="device-name"
            value={name}
            maxLength={40}
            required
            onChange={(e) => setName(e.target.value)}
            className="min-h-11 rounded-xl bg-white px-3 shadow-sm ring-1 ring-black/10 outline-none focus:ring-2 focus:ring-blue-500 dark:bg-neutral-900 dark:ring-white/10"
          />
          <Button type="submit" disabled={busy || !name.trim()} className="mt-2">
            {text.action}
          </Button>
          {guestsWelcome && (
            <>
              <Button variant="secondary" disabled={busy || !name.trim()} onClick={() => void joinAsGuest()}>
                Join as a guest
              </Button>
              <p className="text-center text-sm text-neutral-500">
                Guests can send for an hour; the owner accepts each drop.
              </p>
            </>
          )}
        </form>
      )}

      {error && (
        <p role="alert" className="mt-4 text-red-600 dark:text-red-400">
          {error}
        </p>
      )}
    </main>
  )
}
