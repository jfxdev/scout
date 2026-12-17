import { useCallback, useEffect, useRef, useState } from 'react'
import { request } from './api'

// useLoad reads a GET endpoint, keeping the previous value while reloading.
export function useLoad<T>(path: string | null, refreshMs = 0) {
  const [state, setState] = useState<{ path: string | null; data?: T; error?: string }>({ path })
  const latest = useRef(0)

  const reload = useCallback(async () => {
    if (!path) return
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
    void reload()
    if (!refreshMs) return
    const timer = setInterval(() => {
      if (!document.hidden) void reload()
    }, refreshMs)
    return () => clearInterval(timer)
  }, [reload, refreshMs])

  const current = state.path === path
  return {
    data: current ? state.data : undefined,
    error: current ? state.error : undefined,
    reload,
  }
}
