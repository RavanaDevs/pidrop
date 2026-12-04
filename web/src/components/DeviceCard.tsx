import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type DragEvent, type FormEvent } from 'react'
import { api, ApiError } from '../lib/api'
import { formatBytes, platformIcon, summarizeItems } from '../lib/format'
import type { Device, Transfer } from '../lib/types'
import { CancelledError, sendFiles, stopUploads, uploadErrorMessage } from '../lib/upload'
import { useLive } from '../state/live'
import { Button, Card, ProgressBar } from './ui'

function errorText(e: unknown): string {
  if (e instanceof ApiError) return e.message
  return uploadErrorMessage(e)
}

/** Bytes on the server for a drop, from live progress where we have it. */
export function sentBytes(t: Transfer, progress: Record<string, number> | undefined): number {
  return t.items.reduce((sum, it) => sum + (it.complete ? it.size : Math.max(progress?.[it.id] ?? 0, it.received)), 0)
}

/** One other device: drop files on it, or pick files or type text to send. */
export function DeviceCard({ device, outgoing }: { device: Device; outgoing: Transfer[] }) {
  const [over, setOver] = useState(false)
  const [composing, setComposing] = useState(false)
  const [text, setText] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)
  const progress = useLive((s) => s.progress)

  const refreshSent = () => qc.invalidateQueries({ queryKey: ['transfers', 'sent'] })

  const send = async (files: File[]) => {
    if (files.length === 0) return
    try {
      await sendFiles(device.id, files, refreshSent)
    } catch (e) {
      if (!(e instanceof CancelledError)) toast({ tone: 'error', title: `Couldn’t send to ${device.name}`, body: errorText(e) })
    }
    void refreshSent()
  }

  const sendText = async (e: FormEvent) => {
    e.preventDefault()
    if (!text.trim()) return
    try {
      await api.sendText(device.id, text)
      setText('')
      setComposing(false)
      toast({ title: `Sent to ${device.name}` })
      void refreshSent()
    } catch (err) {
      toast({ tone: 'error', title: `Couldn’t send to ${device.name}`, body: errorText(err) })
    }
  }

  const cancel = async (t: Transfer) => {
    stopUploads(t.id)
    try {
      await api.removeTransfer(t.id)
    } catch (e) {
      toast({ tone: 'error', title: errorText(e) })
    }
    useLive.getState().clearProgress(t.id)
    void refreshSent()
  }

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    void send(Array.from(e.dataTransfer.files))
  }

  return (
    <div
      onDragOver={(e) => {
        if (!e.dataTransfer.types.includes('Files')) return
        e.preventDefault()
        e.dataTransfer.dropEffect = 'copy'
        setOver(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false)
      }}
      onDrop={onDrop}
    >
      <Card className={`relative transition-shadow ${over ? 'ring-2 ring-blue-500' : ''}`}>
        <div className="flex items-center gap-3">
          <div
            className={`relative grid size-12 shrink-0 place-items-center rounded-full bg-neutral-100 text-2xl dark:bg-neutral-800 ${device.online ? '' : 'opacity-50'}`}
            aria-hidden
          >
            {platformIcon(device.platform)}
            <span
              className={`absolute right-0 bottom-0 size-3.5 rounded-full ring-2 ring-white dark:ring-neutral-900 ${device.online ? 'bg-green-500' : 'bg-neutral-400'}`}
            />
          </div>
          <div className="min-w-0 flex-1">
            <div className="truncate font-medium">{device.name}</div>
            <div className="text-sm text-neutral-500">{device.online ? 'Online' : 'Asleep · will receive later'}</div>
          </div>
        </div>

        <div className="mt-3 flex flex-wrap gap-2">
          <Button onClick={() => input.current?.click()}>Send files</Button>
          <Button variant="secondary" onClick={() => setComposing((v) => !v)}>
            Send text
          </Button>
        </div>

        {composing && (
          <form onSubmit={sendText} className="mt-3 flex flex-col gap-2">
            <textarea
              autoFocus
              rows={3}
              value={text}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) void sendText(e)
              }}
              placeholder="Paste a link or type a note"
              className="w-full resize-y rounded-xl bg-neutral-100 p-3 outline-none focus:ring-2 focus:ring-blue-500 dark:bg-neutral-800"
            />
            <div className="flex justify-end">
              <Button type="submit" disabled={!text.trim()}>
                Send
              </Button>
            </div>
          </form>
        )}

        {outgoing.map((t) => {
          const done = sentBytes(t, progress[t.id])
          const ready = t.status === 'ready'
          return (
            <div key={t.id} className="mt-3 flex items-center gap-3">
              <div className="min-w-0 flex-1">
                <div className="flex justify-between gap-2 text-sm">
                  <span className="truncate">{t.kind === 'text' ? 'Text' : summarizeItems(t.items)}</span>
                  <span className="shrink-0 text-neutral-500">
                    {ready
                      ? device.online
                        ? 'Ready'
                        : `Waiting for ${device.name}`
                      : `${formatBytes(done)} of ${formatBytes(t.totalBytes)}`}
                  </span>
                </div>
                {!ready && <ProgressBar value={t.totalBytes ? done / t.totalBytes : 0} />}
              </div>
              <Button variant="danger" className="shrink-0" onClick={() => cancel(t)}>
                Cancel
              </Button>
            </div>
          )
        })}

        {over && (
          <div className="pointer-events-none absolute inset-0 grid place-items-center rounded-2xl bg-blue-600/10 font-medium text-blue-700 dark:text-blue-300">
            Drop to send to {device.name}
          </div>
        )}
        <input
          ref={input}
          type="file"
          multiple
          hidden
          onChange={(e) => {
            void send(Array.from(e.target.files ?? []))
            e.target.value = ''
          }}
        />
      </Card>
    </div>
  )
}
