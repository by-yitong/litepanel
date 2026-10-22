import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import 'cron_form_page.dart';
import 'cron_models.dart';
import 'cron_runs_page.dart';

/// 计划任务:GET /crons;启用开关、立即执行、执行历史、新建/编辑/删除。
class CronsPage extends ConsumerStatefulWidget {
  const CronsPage({super.key});

  @override
  ConsumerState<CronsPage> createState() => _CronsPageState();
}

class _CronsPageState extends ConsumerState<CronsPage> {
  List<CronJob>? _jobs;
  bool _loading = true;
  String? _error;
  int? _togglingId; // 正在切换 enabled 的任务 ID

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
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/crons');
      if (!mounted) return;
      setState(() {
        _jobs = [
          for (final e in list) CronJob.fromMap((e as Map).cast<String, dynamic>()),
        ];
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

  void _snack(String msg, {bool error = false}) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(msg, style: TextStyle(color: error ? context.panel.error : null)),
      ));
  }

  /// 启用/停用:POST /crons/:id/enabled,用返回的更新后对象替换列表项。
  Future<void> _toggle(int index, bool value) async {
    final job = _jobs![index];
    setState(() => _togglingId = job.id);
    try {
      final updated = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/crons/${job.id}/enabled', body: {'enabled': value});
      if (!mounted) return;
      setState(() {
        _jobs![index] = CronJob.fromMap(updated);
        _togglingId = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() => _togglingId = null);
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  Future<void> _create() async {
    final saved = await pushRoot<bool>(context, (_) => const CronFormPage());
    if (saved == true && mounted) _load();
  }

  Future<void> _edit(CronJob job) async {
    final saved = await pushRoot<bool>(context, (_) => CronFormPage(job: job));
    if (saved == true && mounted) _load();
  }

  /// 立即执行:POST /crons/:id/run → {taskId};400(上次未结束)提示原文。
  Future<void> _runNow(CronJob job) async {
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/crons/${job.id}/run');
      if (!mounted) return;
      final taskId = (res['taskId'] as num?)?.toInt() ?? 0;
      _snack('已触发,任务 #$taskId');
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  Future<void> _delete(CronJob job) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '删除任务「${job.name}」?(历史执行记录保留)',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete<dynamic>('/crons/${job.id}');
      if (!mounted) return;
      _snack('已删除');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  Future<void> _openActions(CronJob job) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheetContext) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.edit_outlined, size: 20),
              title: const Text('编辑', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetContext, 'edit'),
            ),
            ListTile(
              leading: const Icon(Icons.play_arrow_outlined, size: 20),
              title: const Text('立即执行', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetContext, 'run'),
            ),
            ListTile(
              leading: const Icon(Icons.history, size: 20),
              title: const Text('执行历史', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetContext, 'runs'),
            ),
            ListTile(
              leading: Icon(Icons.delete_outline, size: 20, color: context.panel.error),
              title: Text('删除', style: TextStyle(fontSize: 14, color: context.panel.error)),
              onTap: () => Navigator.pop(sheetContext, 'delete'),
            ),
          ],
        ),
      ),
    );
    if (!mounted || action == null) return;
    if (action == 'edit') {
      await _edit(job);
    } else if (action == 'run') {
      await _runNow(job);
    } else if (action == 'runs') {
      await pushRoot<void>(context, (_) => CronRunsPage(job: job));
      if (mounted) _load();
    } else if (action == 'delete') {
      await _delete(job);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('计划任务'),
        actions: [
          IconButton(
            tooltip: '新建任务',
            icon: const Icon(Icons.add),
            onPressed: _create,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _jobs == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final jobs = _jobs;
    if (_error != null && jobs == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (jobs == null || jobs.isEmpty) {
      return const EmptyState(text: '暂无计划任务,点右上角 + 新建');
    }
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      itemCount: jobs.length,
      separatorBuilder: (_, _) => const SizedBox(height: 12),
      itemBuilder: (context, i) => _card(jobs[i], i),
    );
  }

  Widget _card(CronJob job, int index) {
    final next = job.nextRunAt;
    final String nextText;
    if (!job.enabled) {
      nextText = '已停用,不参与调度';
    } else if (next == null || next.isEmpty) {
      nextText = '暂无可达的触发时间';
    } else {
      nextText = '下次触发  ${formatTime(next)}';
    }
    return PanelCard(
      onTap: () => _openActions(job),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  job.name,
                  style: Theme.of(context).textTheme.titleMedium,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              const SizedBox(width: 8),
              _typeChip(job.type),
              const SizedBox(width: 4),
              Switch(
                value: job.enabled,
                onChanged: _togglingId == job.id ? null : (v) => _toggle(index, v),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(job.spec, style: monoStyle(fontSize: 12.5, color: context.panel.textMuted)),
          const SizedBox(height: 10),
          Row(
            children: [
              if (job.lastStatus.isEmpty)
                Text('从未执行',
                    style: TextStyle(fontSize: 12, color: context.panel.textMuted))
              else
                StatusChip(status: job.lastStatus),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  job.lastRunAt == null || job.lastRunAt!.isEmpty
                      ? ''
                      : formatTime(job.lastRunAt!),
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                  textAlign: TextAlign.right,
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          Text(nextText, style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
        ],
      ),
    );
  }

  Widget _typeChip(String type) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: context.panel.stopped.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(type, style: monoStyle(fontSize: 11.5, color: context.panel.textMuted)),
    );
  }
}
