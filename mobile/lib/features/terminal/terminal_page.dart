import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:web_socket_channel/web_socket_channel.dart';
import 'package:xterm/xterm.dart';

import '../../core/providers.dart';
import '../../core/theme/theme.dart'; // 固定深色表面:xterm 终端恒黑底,保留 AppColors 直取

/// Web 终端:xterm + WebSocket(/terminal/ws)。
/// 帧协议:{type:output|exit}(服务端)、{type:input|resize}(客户端)。
enum _TermStatus { connecting, connected, disconnected, ended }

class TerminalPage extends ConsumerStatefulWidget {
  const TerminalPage({super.key});

  @override
  ConsumerState<TerminalPage> createState() => _TerminalPageState();
}

class _TerminalPageState extends ConsumerState<TerminalPage> {
  late Terminal _terminal;
  final TerminalController _termCtrl = TerminalController();
  WebSocketChannel? _channel;
  StreamSubscription<dynamic>? _sub;
  _TermStatus _status = _TermStatus.connecting;
  int? _exitCode;
  bool _ctrlArmed = false;
  bool _disposed = false;

  @override
  void initState() {
    super.initState();
    _terminal = _makeTerminal();
    _connect();
  }

  @override
  void dispose() {
    _disposed = true;
    _sub?.cancel();
    // ?. 链短路:catchError 同步吞掉异步关闭错误
    _channel?.sink.close().catchError((_) {});
    _termCtrl.dispose();
    super.dispose();
  }

  // ------------------------------------------------------------- 连接

  /// baseUrl 已含 /api/v1:http(s) → ws(s),拼 /terminal/ws?token=。
  Uri _wsUri() {
    final api = ref.read(apiClientProvider);
    final base = Uri.parse(api.baseUrl);
    return base.replace(
      scheme: base.scheme == 'https' ? 'wss' : 'ws',
      path: '${base.path}/terminal/ws',
      queryParameters: {'token': api.token ?? ''},
    );
  }

  Future<void> _connect() async {
    _exitCode = null;
    _setStatus(_TermStatus.connecting);
    final channel = WebSocketChannel.connect(_wsUri());
    _channel = channel;
    _sub = channel.stream.listen(
      _onData,
      onError: (Object e) => _setStatus(_TermStatus.disconnected),
      onDone: () {
        // exit 帧后服务端关闭连接属正常结束,由 exit 分支置 ended
        if (_exitCode == null) _setStatus(_TermStatus.disconnected);
      },
    );
    try {
      await channel.ready;
      _setStatus(_TermStatus.connected);
      // 服务端预设 80x24,连上即按当前真实尺寸同步(布局后由 onResize 继续跟进)
      _sendJson({
        'type': 'resize',
        'cols': _terminal.viewWidth,
        'rows': _terminal.viewHeight,
      });
    } catch (_) {
      _setStatus(_TermStatus.disconnected);
    }
  }

  Future<void> _reconnect() async {
    if (_status == _TermStatus.connecting) return;
    _sub?.cancel();
    _sub = null;
    try {
      await _channel?.sink.close();
    } catch (_) {}
    _channel = null;
    if (!mounted) return;
    setState(() {
      _terminal = _makeTerminal();
      _exitCode = null;
      _ctrlArmed = false;
    });
    _connect();
  }

  void _setStatus(_TermStatus s) {
    if (_disposed || !mounted || _status == s) return;
    setState(() => _status = s);
  }

  // ------------------------------------------------------------- 帧收发

  Terminal _makeTerminal() => Terminal(onOutput: _sendInput, onResize: _sendResize);

  void _sendResize(int cols, int rows, int pixelWidth, int pixelHeight) {
    if (cols <= 0 || rows <= 0) return;
    _sendJson({'type': 'resize', 'cols': cols, 'rows': rows});
  }

  /// xterm 键盘输出 → input 帧;Ctrl 粘性修饰:下一次字符键转控制码。
  void _sendInput(String data) {
    if (_status != _TermStatus.connected || data.isEmpty) return;
    var payload = data;
    if (_ctrlArmed) {
      final code = _ctrlCodeOf(data);
      if (code != null) payload = String.fromCharCode(code);
      if (mounted && _ctrlArmed) setState(() => _ctrlArmed = false);
    }
    _sendJson({'type': 'input', 'data': payload});
  }

  void _sendJson(Map<String, dynamic> frame) {
    if (_status != _TermStatus.connected) return;
    final ch = _channel;
    if (ch == null) return;
    try {
      ch.sink.add(jsonEncode(frame));
    } catch (_) {}
  }

  /// 'c' → 0x03(Ctrl+C)、'a'~'z' → 1~26,另支持 @ [ \ ] ^ _ 与空格。
  int? _ctrlCodeOf(String data) {
    if (data.length != 1) return null;
    final lower = data.toLowerCase();
    final c = lower.codeUnitAt(0);
    if (c >= 0x61 && c <= 0x7A) return c - 0x60;
    const specials = <String, int>{
      '@': 0,
      ' ': 0,
      '[': 27,
      '\\': 28,
      ']': 29,
      '^': 30,
      '_': 31,
    };
    return specials[lower];
  }

  void _onData(dynamic raw) {
    if (raw is! String) return;
    Map<String, dynamic> frame;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map<String, dynamic>) return;
      frame = decoded;
    } catch (_) {
      return;
    }
    switch (frame['type']) {
      case 'output':
        final data = frame['data'];
        if (data is String) _terminal.write(data);
      case 'exit':
        _exitCode = (frame['code'] as num?)?.toInt() ?? 0;
        _setStatus(_TermStatus.ended);
        _closeChannel();
      default:
        break;
    }
  }

  Future<void> _closeChannel() async {
    _sub?.cancel();
    _sub = null;
    final ch = _channel;
    _channel = null;
    try {
      await ch?.sink.close();
    } catch (_) {}
  }

  // ------------------------------------------------------------- 辅助键

  Future<void> _paste() async {
    final data = await Clipboard.getData('text/plain');
    final text = data?.text;
    if (text == null || text.isEmpty) return;
    _sendInput(text);
  }

  Future<void> _copy() async {
    final text = _terminal.buffer.getText(_termCtrl.selection);
    if (text.isEmpty) {
      _toast('无内容可复制');
      return;
    }
    await Clipboard.setData(ClipboardData(text: text));
    _toast('已复制');
  }

  void _toast(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  // ------------------------------------------------------------- UI

  (String, Color) _statusInfo() => switch (_status) {
        _TermStatus.connecting => ('连接中…', AppColors.pending),
        _TermStatus.connected => ('已连接', AppColors.success),
        _TermStatus.disconnected => ('已断开', AppColors.error),
        _TermStatus.ended => ('会话已结束(code ${_exitCode ?? 0})', AppColors.stopped),
      };

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('终端')),
      body: SafeArea(
        child: Column(
          children: [
            _statusBar(),
            Expanded(
              child: Container(
                width: double.infinity,
                color: AppColors.bg,
                padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                child: TerminalView(
                  _terminal,
                  controller: _termCtrl,
                  theme: _terminalTheme,
                  deleteDetection: true,
                ),
              ),
            ),
            _toolbar(),
          ],
        ),
      ),
    );
  }

  Widget _statusBar() {
    final (label, color) = _statusInfo();
    return Container(
      width: double.infinity,
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
      decoration: const BoxDecoration(
        border: Border(bottom: BorderSide(color: AppColors.cardBorder)),
      ),
      child: Row(
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(label,
                style: const TextStyle(fontSize: 13, color: AppColors.textMuted)),
          ),
          if (_status != _TermStatus.connected)
            TextButton.icon(
              onPressed: _status == _TermStatus.connecting ? null : _reconnect,
              style: TextButton.styleFrom(visualDensity: VisualDensity.compact),
              icon: const Icon(Icons.refresh, size: 16),
              label: const Text('重连'),
            ),
        ],
      ),
    );
  }

  Widget _toolbar() {
    return Container(
      width: double.infinity,
      decoration: const BoxDecoration(
        color: AppColors.card,
        border: Border(top: BorderSide(color: AppColors.cardBorder)),
      ),
      child: SafeArea(
        top: false,
        child: SizedBox(
          height: 48,
          child: ListView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 6),
            children: [
              _keyBtn('Esc', onTap: () => _sendInput('\u001B')),
              _keyBtn('Tab', onTap: () => _sendInput('\u0009')),
              _keyBtn('Ctrl', onTap: () => setState(() => _ctrlArmed = !_ctrlArmed),
                  active: _ctrlArmed),
              _keyBtn('↑', onTap: () => _sendInput('\u001B[A')),
              _keyBtn('↓', onTap: () => _sendInput('\u001B[B')),
              _keyBtn('←', onTap: () => _sendInput('\u001B[D')),
              _keyBtn('→', onTap: () => _sendInput('\u001B[C')),
              _keyBtn('粘贴', icon: Icons.paste_outlined, onTap: _paste),
              _keyBtn('复制', icon: Icons.copy_outlined, onTap: _copy),
            ],
          ),
        ),
      ),
    );
  }

  Widget _keyBtn(String label, {IconData? icon, VoidCallback? onTap, bool active = false}) {
    return Padding(
      padding: const EdgeInsets.only(right: 8),
      child: InkWell(
        borderRadius: BorderRadius.circular(10),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: active ? AppColors.primary : AppColors.inputFill,
            borderRadius: BorderRadius.circular(10),
            border: Border.all(
                color: active ? AppColors.primary : AppColors.cardBorder),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (icon != null) ...[
                Icon(icon,
                    size: 16,
                    color: active ? Colors.white : AppColors.textMuted),
                const SizedBox(width: 4),
              ],
              Text(label,
                  style: TextStyle(
                      fontSize: 13,
                      color: active ? Colors.white : AppColors.textPrimary)),
            ],
          ),
        ),
      ),
    );
  }

  /// 背景与 App 背景、前景浅色、cursor 蓝;ANSI 色板对齐 app 语义色 + xterm 默认值。
  TerminalTheme get _terminalTheme => TerminalTheme(
        cursor: AppColors.primary,
        selection: AppColors.primary.withValues(alpha: 0.40),
        foreground: AppColors.textPrimary,
        background: AppColors.bg,
        black: const Color(0xFF0B1220),
        red: AppColors.error,
        green: AppColors.success,
        yellow: const Color(0xFFE5E510),
        blue: AppColors.primary,
        magenta: const Color(0xFFBC3FBC),
        cyan: const Color(0xFF11A8CD),
        white: AppColors.textPrimary,
        brightBlack: AppColors.textMuted,
        brightRed: const Color(0xFFF14C4C),
        brightGreen: const Color(0xFF23D18B),
        brightYellow: const Color(0xFFF5F543),
        brightBlue: const Color(0xFF7DA2FF),
        brightMagenta: const Color(0xFFD670D6),
        brightCyan: const Color(0xFF29B8DB),
        brightWhite: const Color(0xFFFFFFFF),
        searchHitBackground: const Color(0xFFFFF2B2),
        searchHitBackgroundCurrent: const Color(0xFF31FF26),
        searchHitForeground: const Color(0xFF000000),
      );
}
