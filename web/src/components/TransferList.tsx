import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, contentUrl } from '../lib/api'
import { findLink, formatBytes, summarizeItems, timeAgo } from '../lib/format'
import { copyText, openLink, saveTransfer } from '../lib/receive'
import type { Transfer } from '../lib/types'
import { stopUploads } from '../lib/upload'
import { useLive } from '../state/live'
import { sentBytes } from '../lib/progress'
import { Button, Card, ProgressBar } from './ui'

const statusText: Record<string, string> = {
  created: 'Waiting to start',
  uploading: 'On its way',
  ready: 'Ready',
  delivered: 'Delivered',
  cancelled: 'Cancelled',
  expired: 'Expired',
  awaiting_accept: 'Waiting for accept',
  declined: 'Declined',
}

function active(t: Transfer) {
  return t.status === 'created' || t.status === 'uploading' || t.status === 'ready'
}

/** Received or sent drops from the last 7 days. */
export function TransferList({ box, nameOf }: { box: 'inbox' | 'sent'; nameOf: (id: string) => string }) {
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)
  const progress = useLive((s) => s.progress)
  const q = useQuery({ queryKey: ['transfers', box], queryFn: () => api.transfers(box).then((r) => r.transfers) })
  const list = q.data ?? []

  const run = async (fn: () => Promise<void>) => {
    try {
      await fn()
    } catch (e) {
      toast({ tone: 'error', title: e instanceof ApiError ? e.message : 'That didn’t work. Try again.' })
    }
    void qc.invalidateQueries({ queryKey: ['transfers'] })
  }

  const remove = (t: Transfer) =>
    run(async () => {
      stopUploads(t.id)
      await api.removeTransfer(t.id)
    })

  return (
    <section className="mt-8">
      <h2 className="mb-2 px-1 text-sm font-semibold tracking-wide text-neutral-500 uppercase">
        {box === 'inbox' ? 'Received' : 'Sent'}
      </h2>
      {list.length === 0 ? (
        <p className="px-1 text-neutral-500">
          {q.isPending ? 'Loading' : box === 'inbox' ? 'Nothing received this week.' : 'Nothing sent this week.'}
        </p>
      ) : (
        <Card className="divide-y divide-neutral-200 p-0 dark:divide-neutral-800">
          {list.map((t) => {
            const peer = nameOf(box === 'inbox' ? t.from : t.to)
            const arriving = t.status === 'created' || t.status === 'uploading'
            const done = sentBytes(t, progress[t.id])
            const images = t.items.filter((it) => it.mime.startsWith('image/') && it.mime !== 'image/svg+xml')
            return (
              <div key={t.id} className="p-4">
                <div className="flex items-start gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium">{t.kind === 'text' ? 'Text' : summarizeItems(t.items)}</div>
                    <div className="text-sm text-neutral-500">
                      {box === 'inbox' ? 'From' : 'To'} {peer} · {timeAgo(t.createdAt)}
                      {t.kind === 'files' && ` · ${formatBytes(t.totalBytes)}`} · {statusText[t.status] ?? t.status}
                    </div>
                  </div>
                  <button
                    type="button"
                    aria-label={active(t) ? 'Cancel' : 'Remove from history'}
                    title={active(t) ? 'Cancel' : 'Remove from history'}
                    className="grid size-11 shrink-0 place-items-center rounded-full text-neutral-400 hover:bg-neutral-100 hover:text-neutral-700 dark:hover:bg-neutral-800"
                    onClick={() => remove(t)}
                  >
                    ✕
                  </button>
                </div>

                {arriving && (
                  <div className="mt-2">
                    <ProgressBar value={t.totalBytes ? done / t.totalBytes : 0} />
                  </div>
                )}

                {t.kind === 'text' && t.text && (
                  <p className="mt-2 rounded-xl bg-neutral-100 p-3 break-words whitespace-pre-wrap dark:bg-neutral-800">
                    {t.text}
                  </p>
                )}

                {box === 'inbox' && t.filesAvailable && !arriving && images.length > 0 && (
                  <div className="mt-2 flex gap-2 overflow-x-auto">
                    {images.slice(0, 6).map((it) => (
                      <img
                        key={it.id}
                        src={contentUrl(it.id, true)}
                        alt={it.name}
                        loading="lazy"
                        className="size-20 shrink-0 rounded-lg object-cover"
                      />
                    ))}
                  </div>
                )}

                {box === 'inbox' && (t.status === 'ready' || t.status === 'delivered') && (
                  <div className="mt-2 flex flex-wrap gap-2">
                    {t.kind === 'files' && t.filesAvailable && (
                      <Button onClick={() => run(() => saveTransfer(t))}>
                        {t.status === 'ready' ? 'Save' : 'Save again'}
                      </Button>
                    )}
                    {t.kind === 'text' && (
                      <Button onClick={() => run(() => copyText(t))}>Copy</Button>
                    )}
                    {t.kind === 'text' && findLink(t.text ?? '') && (
                      <Button variant="secondary" onClick={() => run(() => openLink(t))}>
                        Open
                      </Button>
                    )}
                  </div>
                )}
              </div>
            )
          })}
        </Card>
      )}
    </section>
  )
}
