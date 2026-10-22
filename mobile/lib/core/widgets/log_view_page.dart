import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../theme/theme.dart'; // 固定深色表面:日志查看器恒深底,保留 AppColors 直取

/// 日志查看页(后续卡用于应用/任务/Caddy 等日志):
/// 等宽字体 + tabular,只增 ListBody,自动滚底,顶部复制按钮。
class LogViewPage extends StatefulWidget {
  const LogViewPage({
    super.key,
    required this.title,
    required this.initialLines,
    this.follow,
  });

  final String title;
  final Future<List<String>> initialLines;
  final Stream<String>? follow;

  @override
  State<LogViewPage> createState() => _LogViewPageState();
}

class _LogViewPageState extends State<LogViewPage> {
  final _scroll = ScrollController();
  final _lines = <String>[];
  bool _loading = true;
  String? _error;
  Stream<String>? _subscribed;
  StreamSubscription<String>? _sub;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final initial = await widget.initialLines;
      if (!mounted) return;
      setState(() {
        _lines
          ..clear()
          ..addAll(initial);
        _loading = false;
      });
      _jumpToBottom();
      _subscribeFollow();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  void _subscribeFollow() {
    final stream = widget.follow;
    if (stream == null || _subscribed != null) return;
    _subscribed = stream;
    _sub = stream.listen((line) {
      if (!mounted) return;
      setState(() => _lines.add(line));
      _jumpToBottom();
    }, onError: (Object _) {
      // 流中断:保留已加载内容并提示(历史行可能由该流携带,中断需可见)
      if (!mounted) return;
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(const SnackBar(content: Text('实时日志流已断开')));
    });
  }

  void _jumpToBottom() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_scroll.hasClients) {
        _scroll.jumpTo(_scroll.position.maxScrollExtent);
      }
    });
  }

  @override
  void dispose() {
    _sub?.cancel();
    _scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(widget.title),
        actions: [
          IconButton(
            tooltip: '复制全部',
            icon: const Icon(Icons.copy_outlined, size: 20),
            onPressed: _lines.isEmpty
                ? null
                : () async {
                    await Clipboard.setData(ClipboardData(text: _lines.join('\n')));
                    if (context.mounted) {
                      ScaffoldMessenger.of(context)
                        ..hideCurrentSnackBar()
                        ..showSnackBar(const SnackBar(content: Text('已复制到剪贴板')));
                    }
                  },
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(_error!, textAlign: TextAlign.center,
                style: const TextStyle(fontSize: 13, color: AppColors.textMuted)),
            TextButton(onPressed: _load, child: const Text('重试')),
          ],
        ),
      );
    }
    if (_lines.isEmpty) {
      return const Center(
          child: Text('暂无日志', style: TextStyle(fontSize: 14, color: AppColors.textMuted)));
    }
    return SelectionArea(
      child: ListView.builder(
        controller: _scroll,
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
        itemCount: _lines.length,
        itemBuilder: (_, i) => Text(
          _lines[i],
          style: monoStyle(fontSize: 12.5, color: AppColors.textPrimary),
        ),
      ),
    );
  }
}
