import { useQueryClient } from '@tanstack/react-query'
import { useCallback } from 'react'
import { api, ApiError } from '../lib/api'
import type { Device } from '../lib/types'
import { CancelledError, sendFiles, uploadErrorMessage } from '../lib/upload'
import { useLive } from '../state/live'

function errorText(e: unknown): string {
  return e instanceof ApiError ? e.message : uploadErrorMessage(e)
}

/** Sends files or text to a device and reports failures as toasts. */
export function useSend() {
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)

  const refresh = useCallback(() => void qc.invalidateQueries({ queryKey: ['transfers', 'sent'] }), [qc])

  const files = useCallback(
    async (to: Device, list: File[]): Promise<boolean> => {
      if (list.length === 0) return false
      try {
        await sendFiles(to.id, list, refresh)
        return true
      } catch (e) {
        if (!(e instanceof CancelledError)) toast({ tone: 'error', title: `Couldn’t send to ${to.name}`, body: errorText(e) })
        return false
      } finally {
        refresh()
      }
    },
    [refresh, toast],
  )

  const text = useCallback(
    async (to: Device, value: string): Promise<boolean> => {
      try {
        await api.sendText(to.id, value)
        refresh()
        return true
      } catch (e) {
        toast({ tone: 'error', title: `Couldn’t send to ${to.name}`, body: errorText(e) })
        return false
      }
    },
    [refresh, toast],
  )

  return { files, text }
}
