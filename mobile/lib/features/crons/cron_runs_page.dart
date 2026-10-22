import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/api/sse.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import 'cron_models.dart';

/// 执行历史:GET /crons/:id/runs(最近 20 条 Task);点击查看执行日志。
class CronRunsPage extends ConsumerStatefulWidget {
  const CronRunsPage({super.key, required this.job});

  final CronJob job;

  @override
  ConsumerState<CronRunsPage> createState() => _CronRunsPageState();
}

class _CronRunsPageState extends ConsumerState<CronRunsPage> {
  List<CronRun>? _runs;
  bool _loading = true;
  String? _error;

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
      final list =
          await ref.read(apiClientProvider).get<List<dynamic>>('/crons/${widget.job.id}/runs');
      if (!mounted) return;
      setState(() {
        _runs = [for (final e in list) CronRun.fromMap((e as Map).cast<String, dynamic>())];
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : e.toString();
      });
    }
  }

  /// 打开任务日志:初始 tail=200,追加 SSE follow=1 流。
  void _openLog(CronRun run) {
    final api = ref.read(apiClientProvider);
    pushRoot<void>(
      context,
      (_) => LogViewPage(
        title: '任务 #${run.id} 日志',
        initialLines: Future.value(const <String>[]),
        follow: api.sseLines(
          path: '/tasks/${run.id}/logs',
          query: {'tail': '200', 'follow': '1'},
        ),
      ),
    );
  }

  static String _elapsed(String? startedAt, String? finishedAt) {
    final s = DateTime.tryParse(startedAt ?? '');
    final f = DateTime.tryParse(finishedAt ?? '');
    if (s == null || f == null) return '--';
    final ms = f.difference(s).inMilliseconds;
    if (ms < 0) return '--';
    if (ms < 1000) return '${ms}ms';
    if (ms < 60000) return '${(ms / 1000).toStringAsFixed(1)}s';
    return '${(ms / 60000).toStringAsFixed(1)}min';
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text('执行历史 · ${widget.job.name}',
            maxLines: 1, overflow: TextOverflow.ellipsis),
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _runs == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final runs = _runs;
    if (_error != null && runs == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (runs == null || runs.isEmpty) {
      return const EmptyState(text: '暂无执行记录');
    }
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      itemCount: runs.length,
      separatorBuilder: (_, _) => const SizedBox(height: 10),
      itemBuilder: (context, i) {
        final run = runs[i];
        return PanelCard(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
          onTap: () => _openLog(run),
          child: Row(
            children: [
              StatusChip(status: run.status),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('任务 #${run.id}',
                        style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600)),
                    const SizedBox(height: 2),
                    Text(
                      run.createdAt == null ? '--' : formatTime(run.createdAt!),
                      style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                    ),
                  ],
                ),
              ),
              Text(
                _elapsed(run.startedAt, run.finishedAt),
                style: monoStyle(fontSize: 12, color: context.panel.textMuted),
              ),
              const SizedBox(width: 4),
              Icon(Icons.chevron_right, size: 18, color: context.panel.textMuted),
            ],
          ),
        );
      },
    );
  }
}
