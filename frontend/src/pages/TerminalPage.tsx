/**
 * Web 终端页(/terminal):全高终端卡片(工具条浅色 + 终端区深色)。
 * 状态机:连接中 → 已连接 →(exit)已结束/超限 或(onclose)已断开;
 * 断线不重连,「新建会话」整体重建 WS 与终端。
 */
import { Plus, Unplug } from 'lucide-react'
import { useCallback, useRef, useState } from 'react'
import {
  TerminalArea,
  type TerminalAreaHandle,
  type TerminalPhase,
  type TerminalSize,
} from '../components/terminal/TerminalArea'
import { Badge, StatusDot } from '../components/ui/Badge'
import { Button } from '../components/ui/Button'
import { Card } from '../components/ui/Card'
import { useToast } from '../components/ui/Toast'

const INITIAL_SIZE: TerminalSize = { cols: 80, rows: 24 }

type PhaseTone = 'blue' | 'emerald' | 'red' | 'slate'

/** 状态徽章参数:沿用面板语义色(连接中 blue / 已连接 emerald / 断开与正常退出 slate / 异常 red) */
function phaseBadge(phase: TerminalPhase): { tone: PhaseTone; label: string; pulse: boolean } {
  switch (phase.kind) {
    case 'connecting':
      return { tone: 'blue', label: '连接中', pulse: true }
    case 'connected':
      return { tone: 'emerald', label: '已连接', pulse: false }
    case 'closed':
      return { tone: 'slate', label: '已断开', pulse: false }
    case 'limit':
      return { tone: 'red', label: '会话数超限', pulse: false }
    case 'exited':
      return {
        tone: phase.code === 0 ? 'slate' : 'red',
        label: `已结束(退出码 ${phase.code})`,
        pulse: false,
      }
  }
}

export default function TerminalPage() {
  const { toast } = useToast()
  const areaRef = useRef<TerminalAreaHandle>(null)
  const [phase, setPhase] = useState<TerminalPhase>({ kind: 'connecting' })
  const [size, setSize] = useState<TerminalSize>(INITIAL_SIZE)

  // 以下回调保持引用稳定:TerminalArea 的会话 effect 依赖它们,变更会导致终端被重建
  const handlePhaseChange = useCallback((next: TerminalPhase) => setPhase(next), [])
  const handleSizeChange = useCallback((next: TerminalSize) => setSize(next), [])
  // WS 拿不到 HTTP 状态码(如 401 由页面跳转逻辑另行处理),异常断开统一提示
  const handleConnectionLost = useCallback(() => toast('连接已断开', 'error'), [toast])
  const handleRestart = useCallback(() => {
    setPhase({ kind: 'connecting' })
    areaRef.current?.restart()
  }, [])

  const badge = phaseBadge(phase)
  const canDisconnect = phase.kind === 'connecting' || phase.kind === 'connected'
  const canRestart = phase.kind !== 'connecting'

  return (
    <div className="flex h-[calc(100dvh_-_11rem)] min-h-[26rem] flex-col gap-4">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">终端</h1>
          <p className="mt-1 text-sm text-slate-500">Web SSH 交互终端 · 面板全局最多 5 个并发会话</p>
        </div>
      </header>

      <Card className="flex min-h-0 flex-1 flex-col overflow-hidden">
        {/* 工具条(浅色):状态 + 尺寸 + 会话操作 */}
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
          <div className="flex min-w-0 items-center gap-3">
            <Badge tone={badge.tone}>
              <StatusDot tone={badge.tone} pulse={badge.pulse} />
              {badge.label}
            </Badge>
            <span className="font-mono text-xs text-slate-400">
              {size.cols}×{size.rows}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <Button size="sm" variant="primary" disabled={!canRestart} onClick={handleRestart}>
              <Plus className="size-3.5" />
              新建会话
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={!canDisconnect}
              onClick={() => areaRef.current?.disconnect()}
            >
              <Unplug className="size-3.5" />
              断开
            </Button>
          </div>
        </div>

        {/* 终端区(深色 slate-950),由 TerminalArea 挂载 xterm 与会话遮罩 */}
        <TerminalArea
          ref={areaRef}
          phase={phase}
          onPhaseChange={handlePhaseChange}
          onSizeChange={handleSizeChange}
          onConnectionLost={handleConnectionLost}
          onRestart={handleRestart}
        />
      </Card>
    </div>
  )
}
