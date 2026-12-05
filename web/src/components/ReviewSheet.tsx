import { useState } from 'react'
import { api, ApiError } from '../lib/api'
import { formatBytes, summarizeItems } from '../lib/format'
import type { Transfer } from '../lib/types'
import { useLive } from '../state/live'
import { FileIcon } from './icons'
import { Button, Sheet } from './ui'

/**
 * A guest's drop waits here for Accept or Decline. Nothing from a guest
 * can be opened or downloaded before it is accepted.
 */
export function ReviewSheet({
  transfer: t,
  fromName,
  onAccepted,
  onClose,
}: {
  transfer: Transfer
  fromName: string
  onAccepted: (t: Transfer) => void
  onClose: () => void
}) {
  const toast = useLive((s) => s.toast)
  const [busy, setBusy] = useState(false)

  const decide = async (accept: boolean) => {
    setBusy(true)
    try {
      if (accept) {
        await api.accept(t.id)
        onAccepted({ ...t, status: 'ready' })
      } else {
        await api.decline(t.id)
        onClose()
      }
    } catch (e) {
      toast({ tone: 'error', title: e instanceof ApiError ? e.message : 'That didn’t work. Try again.' })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet label="A guest wants to send you something" onClose={onClose}>
      <h2 className="text-xl font-semibold">
        {fromName} wants to send you {t.kind === 'text' ? 'a message' : summarizeItems(t.items)}
      </h2>
      <p className="mt-1 text-neutral-500">
        {fromName} is a guest on your Wi-Fi. Accept only if you expect it.
        {t.kind === 'files' && ` · ${formatBytes(t.totalBytes)}`}
      </p>
      <div className="my-4 max-h-[40dvh] overflow-y-auto">
        {t.kind === 'text' ? (
          <p className="rounded-xl bg-neutral-100 p-4 break-words whitespace-pre-wrap dark:bg-neutral-800">{t.text}</p>
        ) : (
          <div className="flex flex-col gap-2">
            {t.items.map((it) => (
              <div key={it.id} className="flex items-center gap-3 rounded-xl bg-neutral-100 p-3 dark:bg-neutral-800">
                <FileIcon className="size-6 shrink-0 text-neutral-500" />
                <span className="min-w-0 flex-1 truncate">{it.name}</span>
                <span className="shrink-0 text-sm text-neutral-500">{formatBytes(it.size)}</span>
              </div>
            ))}
          </div>
        )}
      </div>
      <div className="grid grid-cols-2 gap-3">
        <Button variant="secondary" disabled={busy} onClick={() => void decide(false)}>
          Decline
        </Button>
        <Button disabled={busy} onClick={() => void decide(true)}>
          Accept
        </Button>
      </div>
    </Sheet>
  )
}
