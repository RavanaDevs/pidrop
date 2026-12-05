import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useRef } from 'react'
import { autoSaveSupported, folderPermission, getFolder, saveToFolder } from '../lib/autosave'
import { summarizeItems } from '../lib/format'
import type { Transfer } from '../lib/types'
import { useLive } from '../state/live'

/**
 * Returns autoSave(t): saves a ready drop into the chosen folder. It
 * resolves true when it took care of the drop (saved it, or asked for
 * folder permission with an Allow toast), and false when the person
 * should open it by hand instead.
 */
export function useAutoSave() {
  const qc = useQueryClient()
  const toast = useLive((s) => s.toast)
  const busy = useRef(new Set<string>())

  const save = useCallback(
    async (t: Transfer, dir: FileSystemDirectoryHandle): Promise<boolean> => {
      if (busy.current.has(t.id)) return true
      busy.current.add(t.id)
      try {
        const names = await saveToFolder(t, dir)
        toast({
          key: t.id,
          title: names.length === 1 ? `Saved ${names[0]}` : `Saved ${names.length} files`,
          body: `In “${dir.name}”`,
        })
        void qc.invalidateQueries({ queryKey: ['transfers'] })
        return true
      } catch {
        toast({ tone: 'error', title: `Couldn’t save into “${dir.name}”`, body: 'Open it from the list instead.' })
        return false
      } finally {
        busy.current.delete(t.id)
      }
    },
    [qc, toast],
  )

  return useCallback(
    async (t: Transfer): Promise<boolean> => {
      if (!autoSaveSupported() || t.kind !== 'files' || t.status !== 'ready') return false
      const dir = await getFolder()
      if (!dir) return false
      const permission = await folderPermission(dir).catch(() => 'denied' as const)
      if (permission === 'granted') return save(t, dir)
      if (permission === 'prompt') {
        // The browser forgot the permission (after a restart, say). Asking
        // needs a tap, so offer one.
        toast({
          key: t.id,
          title: summarizeItems(t.items),
          body: `Allow PiDrop to save into “${dir.name}”`,
          action: {
            label: 'Allow',
            run: () => void folderPermission(dir, true).then((p) => p === 'granted' && save(t, dir)),
          },
        })
        return true
      }
      return false
    },
    [save, toast],
  )
}
