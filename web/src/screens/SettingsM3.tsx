import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Button } from '../components/ui'
import { api, ApiError } from '../lib/api'
import { autoSaveSupported, chooseFolder, folderPermission, forgetFolder, getFolder } from '../lib/autosave'
import { detectPlatform } from '../lib/format'
import { isStandalone } from '../lib/install'
import { disablePush, enablePush, pushSupported } from '../lib/push'
import type { Device } from '../lib/types'
import { useLive } from '../state/live'

const muted = 'text-neutral-600 dark:text-neutral-400'

function errorText(e: unknown) {
  return e instanceof ApiError ? e.message : 'That didn’t work. Try again.'
}

/** Notifications when the app is closed (Web Push). */
export function Notifications({ me }: { me: Device }) {
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)
  const [busy, setBusy] = useState(false)
  const key = useQuery({ queryKey: ['pushKey'], queryFn: api.pushKey, retry: false, staleTime: Infinity })

  if (detectPlatform() === 'ios' && !isStandalone()) {
    return (
      <p className={muted}>
        On iPhone, notifications work in the Home Screen app (iOS 16.4 or later). Add PiDrop to the Home Screen
        first (see Install).
      </p>
    )
  }
  if (!pushSupported()) return <p className={muted}>This browser can’t show notifications from PiDrop.</p>
  if (key.error instanceof ApiError && key.error.code === 'push_off') {
    return <p className={muted}>Notifications aren’t set up on the PiDrop server yet.</p>
  }

  const on = me.hasPush && Notification.permission === 'granted'
  const toggle = async () => {
    setBusy(true)
    try {
      if (on) await disablePush()
      else await enablePush()
      qc.setQueryData(['me'], { device: { ...me, hasPush: !on } })
      toast({ title: on ? 'Notifications off' : 'Notifications on' })
    } catch (e) {
      toast({ tone: 'error', title: errorText(e) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex items-center justify-between gap-3">
      <p className={muted}>
        {on
          ? 'This device is told when something arrives while PiDrop is closed.'
          : 'Get told when something arrives while PiDrop is closed.'}
      </p>
      <Button variant={on ? 'secondary' : 'primary'} disabled={busy || key.isPending} className="shrink-0" onClick={() => void toggle()}>
        {on ? 'Turn off' : 'Turn on'}
      </Button>
    </div>
  )
}

/** Auto-save into a folder, on Chrome and Edge computers. */
export function Saving() {
  const toast = useLive((s) => s.toast)
  const [folder, setFolder] = useState<string | null | undefined>(undefined)

  useEffect(() => {
    void getFolder().then((d) => setFolder(d?.name ?? null))
  }, [])

  if (!autoSaveSupported()) {
    return <p className={muted}>Received files save as normal downloads. Chrome and Edge can save straight into a folder.</p>
  }

  const pick = async () => {
    try {
      const dir = await chooseFolder()
      if (!dir) return
      await folderPermission(dir, true)
      setFolder(dir.name)
      toast({ title: `Saving into “${dir.name}”` })
    } catch (e) {
      if (!(e instanceof DOMException && e.name === 'AbortError')) toast({ tone: 'error', title: errorText(e) })
    }
  }
  const stop = async () => {
    await forgetFolder()
    setFolder(null)
  }

  return (
    <div>
      <p className={muted}>
        {folder
          ? `Files from your devices save straight into “${folder}”. A second file with the same name becomes “name (2)”.`
          : 'Pick a folder once, such as a PiDrop folder in Downloads, and files from your devices save into it by themselves.'}
      </p>
      <div className="mt-3 flex flex-wrap gap-2">
        <Button variant={folder ? 'secondary' : 'primary'} onClick={() => void pick()}>
          {folder ? 'Change folder' : 'Choose folder'}
        </Button>
        {folder && (
          <Button variant="danger" onClick={() => void stop()}>
            Stop auto-saving
          </Button>
        )}
      </div>
    </div>
  )
}

/** "Everyone for 10 minutes": let guests on the Wi-Fi join and send. */
export function Guests() {
  const toast = useLive((s) => s.toast)
  const until = useLive((s) => s.visibleUntil)
  const setUntil = useLive((s) => s.setVisibleUntil)
  const [now, setNow] = useState(() => Date.now())
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.visibility().then((v) => setUntil(v.until), () => {})
  }, [setUntil])
  useEffect(() => {
    if (!until) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [until])

  const left = Math.max(0, until - now)
  const open = left > 0
  const toggle = async () => {
    setBusy(true)
    try {
      setUntil((await api.setVisibility(!open)).until)
      setNow(Date.now())
    } catch (e) {
      toast({ tone: 'error', title: errorText(e) })
    } finally {
      setBusy(false)
    }
  }
  const mins = Math.floor(left / 60000)
  const secs = Math.floor((left % 60000) / 1000)

  return (
    <div className="flex items-center justify-between gap-3">
      <p className={muted}>
        {open
          ? `Open to guests for ${mins}:${String(secs).padStart(2, '0')} more. They see only your devices, and you accept everything they send.`
          : 'Let a friend on your Wi-Fi send you something. Guests see only your devices, and you accept everything they send.'}
      </p>
      <Button variant={open ? 'secondary' : 'primary'} disabled={busy} className="shrink-0" onClick={() => void toggle()}>
        {open ? 'Close now' : 'Everyone for 10 minutes'}
      </Button>
    </div>
  )
}
