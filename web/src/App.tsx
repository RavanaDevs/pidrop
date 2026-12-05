import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MotionConfig } from 'motion/react'
import { useCallback, useEffect, useState } from 'react'
import { Toasts } from './components/Toasts'
import { Button } from './components/ui'
import { api, ApiError } from './lib/api'
import { goHome, readRoute } from './lib/route'
import type { Device } from './lib/types'
import { Join } from './screens/Join'
import { Main } from './screens/Main'

export default function App() {
  const qc = useQueryClient()
  const [route] = useState(() => readRoute(location))
  const [shareId] = useState(() => new URLSearchParams(location.search).get('share'))
  const [openId] = useState(() => new URLSearchParams(location.search).get('open'))
  const me = useQuery({
    queryKey: ['me'],
    queryFn: api.me,
    retry: (n, err) => !(err instanceof ApiError && err.status === 401) && n < 2,
    refetchOnWindowFocus: false,
  })
  const paired = me.data?.device

  // A paired device that opens an old setup or invite link just goes home.
  useEffect(() => {
    if (paired && route.kind !== 'home') goHome()
  }, [paired, route.kind])

  const onPaired = useCallback(
    (device: Device) => {
      goHome()
      qc.setQueryData(['me'], { device })
    },
    [qc],
  )
  const onUnpaired = useCallback(() => void qc.resetQueries({ queryKey: ['me'] }), [qc])

  let screen
  if (paired) {
    screen = <Main me={paired} onUnpaired={onUnpaired} shareId={shareId} openId={openId} />
  } else if (me.isPending) {
    screen = null
  } else if (me.error instanceof ApiError && me.error.status === 401) {
    screen = <Join route={route} onPaired={onPaired} />
  } else {
    screen = (
      <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-4 px-4">
        <h1 className="text-3xl font-bold tracking-tight">PiDrop</h1>
        <p className="text-neutral-600 dark:text-neutral-400">{me.error?.message}</p>
        <Button onClick={() => void me.refetch()}>Try again</Button>
      </main>
    )
  }

  // Animations follow the OS "reduce motion" setting.
  return (
    <MotionConfig reducedMotion="user">
      {screen}
      <Toasts />
    </MotionConfig>
  )
}
