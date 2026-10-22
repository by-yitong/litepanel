import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/api/sse.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import 'task_labels.dart';

/// 任务详情:完整字段卡;pending/running 显示「取消」并 5s 轮询;
/// 「查看日志」支持 follow=1 SSE。
class TaskDetailPage extends ConsumerStatefulWidget {
  const TaskDetailPage({super.key, required this.taskId});

  final int taskId;

  @override
  ConsumerState<TaskDetailPage> createState() => _TaskDetailPageState();
}

class _TaskDetailPageState extends ConsumerState<TaskDetailPage> {
  static const _pollInterval = Duration(seconds: 5);

  Map<String, dynamic>? _task;
  bool _loading = true;
  bool _cancelling = false;
  String? _error;
  Timer? _timer;

  @override
  void initState() {
    super.initState();
    _fetch();
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  Future<void> _fetch({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final t = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/tasks/${widget.taskId}');
      if (!mounted) return;
      setState(() {
        _task = t;
        _loading = false;
      });
      _syncPolling();
    } catch (e) {
      if (!mounted) return;
      if (silent) return; // 轮询失败静默,保留当前数据
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : e.toString();
      });
    }
  }

  void _syncPolling() {
    final s = (_task?['status'] ?? '').toString();
    final busy = s == 'pending' || s == 'running';
    if (busy && _timer == null) {
      _timer = Timer.periodic(_pollInterval, (_) => _fetch(silent: true));
    } else if (!busy && _timer != null) {
      _timer?.cancel();
      _timer = null;
    }
  }

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _cancel() async {
    if (_cancelling) return;
    setState(() => _cancelling = true);
    try {
      final t = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/tasks/${widget.taskId}/cancel');
      if (!mounted) return;
      setState(() => _task = t);
      _toast('任务已取消');
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    } finally {
      if (mounted) setState(() => _cancelling = false);
    }
    _syncPolling();
  }

  void _openLogs() {
    final api = ref.read(apiClientProvider);
    final task = _task;
    final name = task == null ? '' : ' · ${(task['name'] ?? '').toString()}';
    pushRoot<void>(
      context,
      (_) => LogViewPage(
        title: '任务日志$name',
        // 历史行由 SSE 流尾部携带(tail=200),initialLines 置空避免重复
        initialLines: Future.value(const <String>[]),
        follow: api.sseLines(
            path: '/tasks/${widget.taskId}/logs',
            query: const {'tail': 200, 'follow': 1}),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final task = _task;
    final name = (task?['name'] ?? '').toString();
    return Scaffold(
      appBar: AppBar(
        title: Text(_loading && task == null
            ? '任务详情'
            : (name.isEmpty ? '任务 #${widget.taskId}' : name)),
      ),
      body: _buildBody(task),
    );
  }

  Widget _buildBody(Map<String, dynamic>? task) {
    if (_loading && task == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null && task == null) {
      return ErrorRetry(message: _error!, onRetry: () => _fetch());
    }
    if (task == null) return const SizedBox.shrink();

    final status = (task['status'] ?? '').toString();
    final type = (task['type'] ?? '').toString();
    final error = (task['error'] ?? '').toString();
    final targetId = (task['targetId'] as num?)?.toInt();
    final startedAt = (task['startedAt'] as String?);
    final finishedAt = (task['finishedAt'] as String?);
    final cancellable = status == 'pending' || status == 'running';

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      children: [
        PanelCard(
          child: Row(
            children: [
              Expanded(
                child: Text((task['name'] ?? '').toString(),
                    style: Theme.of(context).textTheme.titleLarge,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis),
              ),
              const SizedBox(width: 8),
              StatusChip(status: status),
            ],
          ),
        ),
        const SizedBox(height: 12),
        PanelSection(
          icon: Icons.task_outlined,
          title: '任务信息',
          child: Column(
            children: [
              _infoRow('类型', taskTypeLabel(type)),
              _infoRow('任务 ID', '#${task['id'] ?? widget.taskId}', mono: true),
              _infoRow('目标',
                  '${taskTargetTypeLabel(task['targetType'] as String?)}${targetId != null ? ' #$targetId' : ''}'),
              _infoRow('发起人', (task['username'] ?? '--').toString()),
              _infoRow('创建时间', formatTime((task['createdAt'] ?? '').toString())),
              _infoRow('开始时间',
                  startedAt == null || startedAt.isEmpty ? '--' : formatTime(startedAt)),
              _infoRow('结束时间',
                  finishedAt == null || finishedAt.isEmpty ? '--' : formatTime(finishedAt)),
              if (error.isNotEmpty) _infoRow('错误', error, danger: true),
            ],
          ),
        ),
        const SizedBox(height: 16),
        OutlinedButton.icon(
          style: OutlinedButton.styleFrom(
            foregroundColor: context.panel.primary,
            side: BorderSide(color: context.panel.primary.withValues(alpha: 0.4)),
            minimumSize: const Size.fromHeight(44),
            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
          ),
          onPressed: _openLogs,
          icon: const Icon(Icons.article_outlined, size: 18),
          label: const Text('查看日志'),
        ),
        if (cancellable) ...[
          const SizedBox(height: 8),
          OutlinedButton.icon(
            style: OutlinedButton.styleFrom(
              foregroundColor: context.panel.error,
              side: BorderSide(color: context.panel.error.withValues(alpha: 0.4)),
              minimumSize: const Size.fromHeight(44),
              shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
            ),
            onPressed: _cancelling ? null : _cancel,
            icon: const Icon(Icons.cancel_outlined, size: 18),
            label: const Text('取消任务'),
          ),
        ],
      ],
    );
  }

  Widget _infoRow(String label, String value,
      {bool danger = false, bool mono = false}) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 76,
            child: Text(label,
                style:
                    TextStyle(fontSize: 13, color: context.panel.textMuted)),
          ),
          Expanded(
            child: Text(
              value,
              textAlign: TextAlign.right,
              style: mono
                  ? monoStyle(
                      fontSize: 12.5,
                      color: danger ? context.panel.error : context.panel.textPrimary)
                  : TextStyle(
                      fontSize: 13,
                      color: danger ? context.panel.error : context.panel.textPrimary),
            ),
          ),
        ],
      ),
    );
  }
}
