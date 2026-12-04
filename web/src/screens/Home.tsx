import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent } from 'react'
import { AddDevice } from '../components/AddDevice'
import { ApproveSheet } from '../components/ApproveSheet'
import { DeviceCard } from '../components/DeviceCard'
import { TransferList } from '../components/TransferList'
import { Button } from '../components/ui'
import { api, ApiError } from '../lib/api'
import { summarizeItems } from '../lib/format'
import { copyText, saveTransfer } from '../lib/receive'
import type { Device, PairRequest, Transfer } from '../lib/types'
import { stopUploads } from '../lib/upload'
import { connectLive } from '../lib/ws'
import { useLive } from '../state/live'

function handleLive(type: string, data: unknown, me: Device, qc: QueryClient) {
  const live = useLive.getState()
  const refresh = () => void qc.invalidateQueries({ queryKey: ['transfers'] })
  const nameOf = (id: string) => live.devices.find((d) => d.id === id)?.name ?? 'another device'

  switch (type) {
    case 'connected':
      refresh()
      if (me.role === 'owner') {
        api.pendingPairs().then((r) => live.setPairRequests(r.requests), () => {})
      }
      break
    case 'presence':
      live.setDevices((data as { devices: Device[] }).devices)
      break
    case 'transfer.offer':
    case 'transfer.expired':
      refresh()
      break
    case 'transfer.progress': {
      const p = data as { transferId: string; itemId: string; bytes: number }
      live.setProgress(p.transferId, p.itemId, p.bytes)
      break
    }
    case 'transfer.ready': {
      const t = (data as { transfer: Transfer }).transfer
      refresh()
      if (t.to !== me.id) break
      const isText = t.kind === 'text'
      live.toast({
        title: isText ? `Text from ${nameOf(t.from)}` : summarizeItems(t.items),
        body: isText ? t.text?.slice(0, 80) : `From ${nameOf(t.from)}`,
        action: {
          label: isText ? 'Copy' : 'Save',
          run: () => void (isText ? copyText(t) : saveTransfer(t)).then(refresh, refresh),
        },
      })
      break
    }
    case 'transfer.delivered': {
      const id = (data as { transferId: string }).transferId
      const sent = qc.getQueryData<Transfer[]>(['transfers', 'sent'])?.find((t) => t.id === id)
      refresh()
      if (sent && sent.from === me.id) live.toast({ title: `Delivered to ${nameOf(sent.to)}` })
      break
    }
    case 'transfer.cancelled': {
      const { transferId, by } = data as { transferId: string; by: string }
      stopUploads(transferId)
      live.clearProgress(transferId)
      refresh()
      if (by !== me.id) {
        live.toast({ title: by === 'system' ? 'A transfer stalled and was cancelled.' : `${nameOf(by)} cancelled a transfer.` })
      }
      break
    }
    case 'pair.request':
      live.addPairRequest(data as PairRequest)
      break
    case 'pair.resolved':
      live.removePairRequest((data as { id: string }).id)
      break
  }
}

function Header({ me, onAdd }: { me: Device; onAdd: () => void }) {
  const qc = useQueryClient()
  const connected = useLive((s) => s.connected)
  const toast = useLive((s) => s.toast)
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(me.name)

  const save = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const r = await api.rename(name)
      qc.setQueryData(['me'], r)
      setEditing(false)
    } catch (err) {
      toast({ tone: 'error', title: err instanceof ApiError ? err.message : 'Could not rename this device.' })
    }
  }

  return (
    <header className="flex items-start justify-between gap-3">
      <div className="min-w-0">
        <h1 className="text-3xl font-bold tracking-tight">PiDrop</h1>
        {editing ? (
          <form onSubmit={save} className="mt-1 flex gap-2">
            <input
              autoFocus
              value={name}
              maxLength={40}
              onChange={(e) => setName(e.target.value)}
              aria-label="This device's name"
              className="min-h-11 w-48 rounded-xl bg-neutral-100 px-3 outline-none focus:ring-2 focus:ring-blue-500 dark:bg-neutral-800"
            />
            <Button type="submit">Save</Button>
          </form>
        ) : (
          <button
            type="button"
            onClick={() => setEditing(true)}
            className="mt-1 min-h-11 text-left text-neutral-500 hover:text-neutral-800 dark:hover:text-neutral-200"
            title="Rename this device"
          >
            This is <span className="font-medium text-neutral-800 dark:text-neutral-200">{me.name}</span>
            {!connected && <span className="ml-2 text-sm text-amber-600 dark:text-amber-400">· reconnecting</span>}
          </button>
        )}
      </div>
      {me.role === 'owner' && (
        <Button variant="secondary" onClick={onAdd} className="shrink-0">
          Add device
        </Button>
      )}
    </header>
  )
}

export function Home({ me, onUnpaired }: { me: Device; onUnpaired: () => void }) {
  const qc = useQueryClient()
  const devices = useLive((s) => s.devices)
  const [adding, setAdding] = useState(false)

  const seed = useQuery({ queryKey: ['devices'], queryFn: api.devices })
  useEffect(() => {
    if (seed.data && useLive.getState().devices.length === 0) useLive.getState().setDevices(seed.data.devices)
  }, [seed.data])

  useEffect(() => connectLive((type, data) => handleLive(type, data, me, qc), onUnpaired), [me, qc, onUnpaired])

  const sent = useQuery({ queryKey: ['transfers', 'sent'], queryFn: () => api.transfers('sent').then((r) => r.transfers) })
  const nameOf = (id: string) => devices.find((d) => d.id === id)?.name ?? 'A removed device'
  const others = devices.filter((d) => d.id !== me.id)

  return (
    <div className="mx-auto max-w-2xl px-4 pt-[max(env(safe-area-inset-top),1.5rem)] pb-32">
      <Header me={me} onAdd={() => setAdding(true)} />

      <section className="mt-6 flex flex-col gap-3">
        {others.length === 0 ? (
          <p className="rounded-2xl border border-dashed border-neutral-300 p-6 text-center text-neutral-500 dark:border-neutral-700">
            No other devices yet.
            {me.role === 'owner' && ' Tap Add device to pair your phone or laptop.'}
          </p>
        ) : (
          others.map((d) => (
            <DeviceCard
              key={d.id}
              device={d}
              outgoing={(sent.data ?? []).filter(
                (t) => t.to === d.id && (t.status === 'created' || t.status === 'uploading' || t.status === 'ready'),
              )}
            />
          ))
        )}
      </section>

      <TransferList box="inbox" nameOf={nameOf} />
      <TransferList box="sent" nameOf={nameOf} />

      {adding && <AddDevice onClose={() => setAdding(false)} />}
      {me.role === 'owner' && <ApproveSheet />}
    </div>
  )
}
