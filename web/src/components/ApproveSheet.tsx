import { useState } from 'react'
import { api, ApiError } from '../lib/api'
import { useLive } from '../state/live'
import { Button, Sheet } from './ui'

/** "Allow Windows Laptop to join? Code 4821", on every open owner device. */
export function ApproveSheet() {
  const requests = useLive((s) => s.pairRequests)
  const remove = useLive((s) => s.removePairRequest)
  const toast = useLive((s) => s.toast)
  const [busy, setBusy] = useState(false)
  const r = requests[0]
  if (!r) return null

  const decide = async (allow: boolean) => {
    setBusy(true)
    try {
      await api.decidePair(r.id, allow)
    } catch (e) {
      toast({ tone: 'error', title: e instanceof ApiError ? e.message : 'That didn’t work. Try again.' })
    } finally {
      remove(r.id)
      setBusy(false)
    }
  }

  return (
    <Sheet label="Approve a new device">
      <h2 className="text-xl font-semibold">Allow {r.name} to join?</h2>
      <p className="mt-2 text-neutral-600 dark:text-neutral-400">Check that the new device shows this code:</p>
      <p className="my-4 text-center font-mono text-5xl font-semibold tracking-[0.3em]">{r.code}</p>
      <div className="grid grid-cols-2 gap-3">
        <Button variant="secondary" disabled={busy} onClick={() => decide(false)}>
          Deny
        </Button>
        <Button disabled={busy} onClick={() => decide(true)}>
          Allow
        </Button>
      </div>
    </Sheet>
  )
}
