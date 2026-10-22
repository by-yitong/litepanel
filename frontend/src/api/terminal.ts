/**
 * Web SSH 终端 WebSocket 连接封装(契约:docs/api/terminal.md)。
 * - 地址:wsUrl('/terminal/ws'),token 由 wsUrl 自动拼接为查询参数;
 * - 全部为 JSON 文本帧:input/resize(c→s)、output/exit(s→c);
 * - 不做断线重连:连接关闭即会话销毁,由上层「新建会话」重建。
 */
import { wsUrl } from './client'

/** c→s:写入 PTY 的按键/粘贴内容 */
export interface TerminalInputMessage {
  type: 'input'
  data: string
}

/** c→s:终端尺寸变化(cols/rows 需 > 0,否则服务端忽略) */
export interface TerminalResizeMessage {
  type: 'resize'
  cols: number
  rows: number
}

export type TerminalClientMessage = TerminalInputMessage | TerminalResizeMessage

/** s→c:PTY 输出(UTF-8 有损转换,高频帧) */
export interface TerminalOutputMessage {
  type: 'output'
  data: string
}

/** s→c:shell 退出(code 为 -1 表示超限/启动失败/被信号杀死) */
export interface TerminalExitMessage {
  type: 'exit'
  code: number
}

export type TerminalServerMessage = TerminalOutputMessage | TerminalExitMessage

export interface TerminalConnectionHandlers {
  /** WS 打开:此时应立即发送 resize 帧同步真实尺寸 */
  onOpen: () => void
  /** PTY 输出(高频,直接写终端,勿经 React state) */
  onOutput: (data: string) => void
  /** shell 退出;limitReached 表示由会话数超限(面板上限 5)导致 */
  onExit: (code: number, limitReached: boolean) => void
  /** 连接结束;hadExit 为 false 即异常断开或客户端主动断开 */
  onClose: (hadExit: boolean) => void
}

/** 会话超限提示特征串(后端固定文案,docs/api/terminal.md「会话行为」) */
const LIMIT_NOTICE_MARKER = '会话数已达上限'

/** 单个终端会话连接:构造即发起 WS,close/dispose 后不可复用 */
export class TerminalConnection {
  private readonly handlers: TerminalConnectionHandlers
  private readonly ws: WebSocket
  private limitNoticeSeen = false
  private exitReceived = false
  private socketEnded = false

  constructor(handlers: TerminalConnectionHandlers) {
    this.handlers = handlers
    this.ws = new WebSocket(wsUrl('/terminal/ws'))
    this.ws.onopen = () => this.handlers.onOpen()
    this.ws.onmessage = (event: MessageEvent<string>) => {
      let message: TerminalServerMessage
      try {
        message = JSON.parse(event.data) as TerminalServerMessage
      } catch {
        return // 非法 JSON 帧直接忽略,与协议容错一致
      }
      if (message.type === 'output') {
        if (!this.limitNoticeSeen && message.data.includes(LIMIT_NOTICE_MARKER)) {
          this.limitNoticeSeen = true
        }
        this.handlers.onOutput(message.data)
      } else if (message.type === 'exit') {
        this.exitReceived = true
        this.handlers.onExit(message.code, message.code < 0 && this.limitNoticeSeen)
      }
      // 未知 type 忽略
    }
    // onerror 后必然 onclose(WHATWG WebSocket 规范),两者收敛为一次 onClose
    this.ws.onclose = () => this.finishSocket()
    this.ws.onerror = () => this.finishSocket()
  }

  /** 发送用户输入(非 OPEN 状态静默丢弃,断开后输入自然失效) */
  sendInput(data: string): void {
    this.send({ type: 'input', data })
  }

  /** 发送终端尺寸(非法值本地拦截,不发) */
  sendResize(cols: number, rows: number): void {
    if (!Number.isFinite(cols) || !Number.isFinite(rows) || cols <= 0 || rows <= 0) return
    this.send({ type: 'resize', cols, rows })
  }

  /** 主动断开:仍会触发一次 onClose,由上层更新状态 */
  close(): void {
    if (this.ws.readyState === WebSocket.CONNECTING || this.ws.readyState === WebSocket.OPEN) {
      this.ws.close()
    }
  }

  /** 组件卸载时静默销毁:先摘掉回调,避免卸载后再触发状态更新 */
  dispose(): void {
    this.ws.onopen = null
    this.ws.onmessage = null
    this.ws.onclose = null
    this.ws.onerror = null
    this.close()
  }

  private finishSocket(): void {
    if (this.socketEnded) return
    this.socketEnded = true
    this.handlers.onClose(this.exitReceived)
  }

  private send(message: TerminalClientMessage): void {
    if (this.ws.readyState !== WebSocket.OPEN) return
    this.ws.send(JSON.stringify(message))
  }
}
