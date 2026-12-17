import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { request } from './api'

// useLoad reads a GET endpoint, keeping the previous value while reloading.
export function useLoad<T>(path: string | null, refreshMs = 0) {
  const [state, setState] = useState<{ path: string | null; data?: T; error?: string }>({ path })
  const latest = useRef(0)
  const active = useRef(path)
  useLayoutEffect(() => {
    active.current = path
  }, [path])

  const reload = useCallback(async () => {
    // A callback kept from an earlier page must not supersede the current one.
    if (!path || path !== active.current) return
    const sequence = ++latest.current
    try {
      const data = await request<T>('GET', path)
      // An older answer must not replace a newer one.
      if (sequence === latest.current) setState({ path, data })
    } catch (error) {
      if (sequence === latest.current) {
        setState((previous) => ({
          path,
          data: previous.path === path ? previous.data : undefined,
          error: (error as Error).message,
        }))
      }
    }
  }, [path])

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    let stopped = false
    // The next poll is scheduled only after the current one settles: an answer
    // slower than the interval is never superseded by the following tick.
    const poll = async (first: boolean) => {
      if (first || !document.hidden) await reload()
      if (!stopped && refreshMs) timer = setTimeout(() => void poll(false), refreshMs)
    }
    void poll(true)
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [reload, refreshMs])

  const current = state.path === path
  return {
    data: current ? state.data : undefined,
    error: current ? state.error : undefined,
    reload,
  }
}
