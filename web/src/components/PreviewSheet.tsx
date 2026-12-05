import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api, ApiError, contentUrl } from '../lib/api'
import { detectPlatform, findLink, formatBytes } from '../lib/format'
import { copyText, openLink, saveTransfer } from '../lib/receive'
import type { Transfer } from '../lib/types'
import { useLive } from '../state/live'
import { FileIcon } from './icons'
import { Button, Sheet } from './ui'

/** Above this, files are saved as downloads rather than through the share sheet. */
const shareLimit = 200e6

const isMobile = () => {
  const p = detectPlatform()
  return p === 'ios' || p === 'android'
}

const previewable = (mime: string) => mime.startsWith('image/') && mime !== 'image/svg+xml'

/** A photo, or its name when this browser can't show it (HEIC outside Safari). */
function Photo({ id, name, single }: { id: string; name: string; single: boolean }) {
  const [failed, setFailed] = useState(false)
  if (failed) {
    return (
      <div className="grid aspect-square place-items-center rounded-xl bg-neutral-100 p-2 text-center text-xs break-all text-neutral-500 dark:bg-neutral-800">
        {name}
      </div>
    )
  }
  return (
    <img
      src={contentUrl(id, true)}
      alt={name}
      onError={() => setFailed(true)}
      className={`w-full rounded-xl object-cover ${single ? 'max-h-80 object-contain' : 'aspect-square'}`}
    />
  )
}

/**
 * Opens a received drop. On a phone, Save hands the files to the system
 * share sheet (Save Image, Save to Files, Photos); on a computer it saves
 * them as downloads. Either way the sender then sees "Delivered".
 */
export function PreviewSheet({
  transfer: t,
  fromName,
  onClose,
}: {
  transfer: Transfer
  fromName: string
  onClose: () => void
}) {
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)
  const [files, setFiles] = useState<File[] | null>(null)
  const [busy, setBusy] = useState(false)
  const useShareSheet =
    t.kind === 'files' && isMobile() && typeof navigator.canShare === 'function' && t.totalBytes <= shareLimit

  // The share sheet must open straight from the tap, so fetch the files
  // as soon as the preview opens rather than after Save is pressed.
  useEffect(() => {
    if (!useShareSheet) return
    let cancelled = false
    Promise.all(
      t.items.map(async (it) => {
        const res = await fetch(contentUrl(it.id))
        if (!res.ok) throw new Error(res.statusText)
        return new File([await res.blob()], it.name, { type: it.mime })
      }),
    ).then(
      (fs) => !cancelled && navigator.canShare({ files: fs }) && setFiles(fs),
      () => {},
    )
    return () => {
      cancelled = true
    }
  }, [t, useShareSheet])

  const finish = async (fn: () => Promise<void>) => {
    setBusy(true)
    try {
      await fn()
      await qc.invalidateQueries({ queryKey: ['transfers'] })
      onClose()
    } catch (e) {
      if (e instanceof DOMException && e.name === 'AbortError') return // share sheet dismissed
      toast({ tone: 'error', title: e instanceof ApiError ? e.message : 'That didn’t work. Try again.' })
    } finally {
      setBusy(false)
    }
  }

  const save = () =>
    finish(async () => {
      if (files) {
        await navigator.share({ files })
        if (t.status === 'ready') await api.delivered(t.id)
      } else {
        await saveTransfer(t)
      }
    })

  const images = t.items.filter((it) => previewable(it.mime))
  const video = t.items.find((it) => it.mime.startsWith('video/'))
  const others = t.items.filter((it) => !previewable(it.mime) && it !== video)
  const title =
    t.kind === 'text'
      ? 'Text'
      : images.length === t.items.length
        ? `${t.items.length} photo${t.items.length === 1 ? '' : 's'}`
        : `${t.items.length} file${t.items.length === 1 ? '' : 's'}`

  return (
    <Sheet label="Received" onClose={onClose}>
      <h2 className="text-xl font-semibold">{title}</h2>
      <p className="text-neutral-500">
        From {fromName}
        {t.kind === 'files' && ` · ${formatBytes(t.totalBytes)}`}
      </p>

      <div className="my-4 max-h-[50dvh] overflow-y-auto">
        {t.kind === 'text' ? (
          <p className="rounded-xl bg-neutral-100 p-4 text-lg break-words whitespace-pre-wrap dark:bg-neutral-800">
            {t.text}
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            {images.length > 0 && (
              <div className={`grid gap-2 ${images.length === 1 ? 'grid-cols-1' : 'grid-cols-3'}`}>
                {images.slice(0, 9).map((it) => (
                  <Photo key={it.id} id={it.id} name={it.name} single={images.length === 1} />
                ))}
              </div>
            )}
            {video && <video src={contentUrl(video.id, true)} controls playsInline className="w-full rounded-xl" />}
            {others.map((it) => (
              <div key={it.id} className="flex items-center gap-3 rounded-xl bg-neutral-100 p-3 dark:bg-neutral-800">
                <FileIcon className="size-6 shrink-0 text-neutral-500" />
                <span className="min-w-0 flex-1 truncate">{it.name}</span>
                <span className="shrink-0 text-sm text-neutral-500">{formatBytes(it.size)}</span>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="flex flex-wrap justify-end gap-2">
        <Button variant="secondary" onClick={onClose}>
          Later
        </Button>
        {t.kind === 'text' ? (
          <>
            {findLink(t.text ?? '') && (
              <Button variant="secondary" disabled={busy} onClick={() => void finish(() => openLink(t))}>
                Open link
              </Button>
            )}
            <Button disabled={busy} onClick={() => void finish(() => copyText(t))}>
              Copy
            </Button>
          </>
        ) : (
          <Button disabled={busy || (useShareSheet && !files && !t.filesAvailable)} onClick={() => void save()}>
            {useShareSheet && files ? 'Save…' : 'Save'}
          </Button>
        )}
      </div>
    </Sheet>
  )
}
