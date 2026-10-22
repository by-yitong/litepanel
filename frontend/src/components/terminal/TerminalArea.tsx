/**
 * 终端视图区:xterm.js 实例 + WebSocket 会话生命周期。
 * 页面通过 TerminalAreaHandle 控制(restart/disconnect),通过回调上报状态;
 * PTY 输出帧直接 term.write,不经过 React state(高频帧性能要求)。
 */
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { CheckCircle2, Plus, TriangleAlert, Unplug } from 'lucide-react'
import { useEffect, useImperativeHandle, useRef, useState, type Ref } from 'react'
import { TerminalConnection } from '../../api/terminal'
import { Button } from '../ui/Button'
import { Spinner } from '../ui/Spinner'

/** 会话状态(由页面持有并传回,用于徽章与遮罩) */
export type TerminalPhase =
  | { kind: 'connecting' }
  | { kind: 'connected' }
  | { kind: 'closed' }
  | { kind: 'exited'; code: number }
  | { kind: 'limit' }

export interface TerminalSize {
  cols: number
  rows: number
}

export interface TerminalAreaHandle {
  /** 重建 WS 与终端(丢弃当前会话) */
  restart: () => void
  /** 主动断开当前连接(保留终端内容与结束遮罩) */
  disconnect: () => void
}

interface TerminalAreaProps {
  phase: TerminalPhase
  onPhaseChange: (phase: TerminalPhase) => void
  onSizeChange: (size: TerminalSize) => void
  /** 异常断开(非主动、非正常退出)→ 页面 toast */
  onConnectionLost: () => void
  onRestart: () => void
  ref?: Ref<TerminalAreaHandle>
}

/** 与 index.css --font-mono 一致的等宽字体栈 */
const MONO_FONT_STACK = 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace'

/** 终端配色跟随 Ink Rail 体系:slate-950 底 + blue-400 光标,禁紫/amber */
const TERM_THEME = {
  background: '#020617',
  foreground: '#cbd5e1',
  cursor: '#60a5fa',
  cursorAccent: '#020617',
  selectionBackground: '#334155',
} as const

/** RO 触发 fit 的防抖间隔:拖拽调整窗口时避免高频重排 */
const FIT_DEBOUNCE_MS = 100

export function TerminalArea({
  phase,
  onPhaseChange,
  onSizeChange,
  onConnectionLost,
  onRestart,
  ref,
}: TerminalAreaProps) {
  const containerRef = useRef<HTMLDivElement>(null)
  const connectionRef = useRef<TerminalConnection | null>(null)
  const userCloseRef = useRef(false)
  // 「新建会话」= 递增 generation,触发下方 effect 完整重建 WS + 终端
  const [generation, setGeneration] = useState(0)

  useImperativeHandle(
    ref,
    () => ({
      restart: () => {
        userCloseRef.current = false
        setGeneration((g) => g + 1)
      },
      disconnect: () => {
        userCloseRef.current = true
        connectionRef.current?.close()
      },
    }),
    [],
  )

  useEffect(() => {
    const container = containerRef.current
    if (!container) return

    const term = new Terminal({
      cols: 80,
      rows: 24,
      cursorBlink: true,
      fontFamily: MONO_FONT_STACK,
      fontSize: 13,
      lineHeight: 1.2,
      scrollback: 5000,
      theme: TERM_THEME,
    })
    const fitAddon = new FitAddon()
    term.loadAddon(fitAddon)
    term.open(container)

    const connection = new TerminalConnection({
      onOpen: () => {
        onPhaseChange({ kind: 'connected' })
        // 契约:连接建立后立即发送 resize 帧同步真实尺寸
        connection.sendResize(term.cols, term.rows)
        term.focus()
      },
      onOutput: (data) => term.write(data),
      onExit: (code, limitReached) => {
        onPhaseChange(limitReached ? { kind: 'limit' } : { kind: 'exited', code })
      },
      onClose: (hadExit) => {
        if (hadExit) return // exit 后的正常关闭,状态已由 onExit 更新
        onPhaseChange({ kind: 'closed' })
        if (!userCloseRef.current) onConnectionLost()
      },
    })
    connectionRef.current = connection

    // 用户输入(含中文输入法合成结果)→ input 帧;非 OPEN 状态由封装层丢弃
    const inputDisposable = term.onData((data) => connection.sendInput(data))
    // fit 引起的尺寸变化 → resize 帧 + 工具条尺寸显示
    const resizeDisposable = term.onResize(({ cols, rows }) => {
      connection.sendResize(cols, rows)
      onSizeChange({ cols, rows })
    })

    let fitTimer = 0
    const fitToContainer = () => {
      try {
        fitAddon.fit()
      } catch {
        // 容器不可测量(隐藏/零尺寸)时跳过本次
      }
    }
    const observer = new ResizeObserver(() => {
      window.clearTimeout(fitTimer)
      fitTimer = window.setTimeout(fitToContainer, FIT_DEBOUNCE_MS)
    })
    observer.observe(container)
    fitToContainer()

    return () => {
      window.clearTimeout(fitTimer)
      observer.disconnect()
      resizeDisposable.dispose()
      inputDisposable.dispose()
      connectionRef.current = null
      connection.dispose()
      term.dispose()
    }
  }, [generation, onPhaseChange, onSizeChange, onConnectionLost])

  return (
    <div
      ref={containerRef}
      aria-label="Web 终端"
      className="relative min-h-0 flex-1 overflow-hidden bg-black p-3"
    >
      <PhaseOverlay phase={phase} onRestart={onRestart} />
    </div>
  )
}

/** 会话遮罩:连接中 / 已断开 / 已结束 / 超限;置顶并拦截交互,即「停用输入」 */
function PhaseOverlay({ phase, onRestart }: { phase: TerminalPhase; onRestart: () => void }) {
  if (phase.kind === 'connected') return null

  if (phase.kind === 'connecting') {
    return (
      <div
        role="status"
        aria-label="正在连接终端"
        className="absolute inset-0 z-10 flex items-center justify-center bg-black/60"
      >
        <Spinner label="正在连接终端" />
      </div>
    )
  }

  let icon = <Unplug className="size-5 text-slate-400" aria-hidden />
  let title = '连接已断开'
  let description = '终端连接已关闭,内容仍保留,可新建会话重新连接。'

  if (phase.kind === 'limit') {
    icon = <TriangleAlert className="size-5 text-danger-ink" aria-hidden />
    title = '会话数超限'
    description = '面板最多同时保留 5 个终端会话,请关闭其他窗口的会话后重试。'
  } else if (phase.kind === 'exited') {
    icon =
      phase.code === 0 ? (
        <CheckCircle2 className="size-5 text-slate-400" aria-hidden />
      ) : (
        <TriangleAlert className="size-5 text-danger-ink" aria-hidden />
      )
    title = `会话已结束(退出码 ${phase.code})`
    description = 'Shell 进程已退出,输入已停用,可新建会话开启新终端。'
  }

  return (
    <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 bg-black/80 px-6 text-center">
      <div className="flex items-center gap-2">
        {icon}
        <p className="text-sm font-medium text-slate-100">{title}</p>
      </div>
      <p className="max-w-sm text-xs leading-relaxed text-slate-400">{description}</p>
      <Button size="sm" variant="primary" className="mt-2" onClick={onRestart}>
        <Plus className="size-3.5" />
        新建会话
      </Button>
    </div>
  )
}
