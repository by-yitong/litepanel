/**
 * EventSource 封装:SSE 日志流,自动拼接 ?token=,组件卸载自动 close。
 * 暂停即断开;继续时重新拉取 tail 历史(服务端会重放最近日志)。
 */
import { useCallback, useEffect, useRef, useState } from 'react'
import { sseUrl } from './client'

export interface LogStreamState {
  lines: string[]
  paused: boolean
  connected: boolean
  pause: () => void
  resume: () => void
}

const MAX_LINES = 800

export function useLogStream(url: string | null): LogStreamState {
  const [lines, setLines] = useState<string[]>([])
  const [paused, setPaused] = useState(false)
  const [connected, setConnected] = useState(false)
  const esRef = useRef<EventSource | null>(null)
  // 新行先缓冲,定时批量 flush,避免日志刷屏时每行触发一次重渲染
  const bufferRef = useRef<string[]>([])

  useEffect(() => {
    if (!url || paused) {
      setConnected(false)
      return
    }
    const es = new EventSource(sseUrl(url))
    esRef.current = es
    es.onopen = () => setConnected(true)
    es.onmessage = (ev: MessageEvent<string>) => {
      bufferRef.current.push(ev.data)
    }
    es.onerror = () => {
      // readyState 2 = 服务端永久拒绝(如 401),停止自动重连提示
      setConnected(es.readyState === EventSource.CLOSED ? false : true)
    }
    const flush = () => {
      if (bufferRef.current.length === 0) return
      const buffered = bufferRef.current
      bufferRef.current = []
      setLines((prev) => {
        const next = prev.concat(buffered)
        return next.length > MAX_LINES ? next.slice(next.length - MAX_LINES) : next
      })
    }
    const timer = window.setInterval(flush, 250)
    return () => {
      window.clearInterval(timer)
      es.close()
      esRef.current = null
      bufferRef.current = []
      setConnected(false)
    }
  }, [url, paused])

  // 切换目标时清空缓冲
  useEffect(() => {
    setLines([])
  }, [url])

  const pause = useCallback(() => setPaused(true), [])
  const resume = useCallback(() => {
    setLines([])
    setPaused(false)
  }, [])

  return { lines, paused, connected, pause, resume }
}
