import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import '../tasks/task_detail_page.dart';
import 'compose_form_page.dart';

/// 编排名称规则(小写字母/数字开头,后续小写字母/数字/_/-,总长 1-64)。
final RegExp kComposeNameRegExp = RegExp(r'^[a-z0-9][a-z0-9_-]{0,63}$');

/// 编排内容上限(与后端 256KB 限制一致,按字符数计)。
const int kComposeMaxContentChars = 256 * 1024;

/// 新建/编辑编排表单校验(纯函数,供表单页与单测共用):
/// 名称不合法 / 内容为空 / 内容超限 → 对应中文提示;合法返回 null。
String? validateComposeForm(String name, String content) {
  if (!kComposeNameRegExp.hasMatch(name)) return '编排名称不合法: $name';
  if (content.trim().isEmpty) return '编排内容不能为空';
  if (content.length > kComposeMaxContentChars) return '编排内容不能超过 256KB';
  return null;
}

/// 容器编排列表(全屏,pushRoot 进入):每项目一张卡(名称/来源/状态/
/// 配置文件),点卡弹操作层:启动/停止/销毁(异步任务,可跳详情)、
/// 编辑与删除(仅面板托管);compose 不可用时顶部黄条提示。
class ComposePage extends ConsumerStatefulWidget {
  const ComposePage({super.key});

  @override
  ConsumerState<ComposePage> createState() => _ComposePageState();
}

class _ComposePageState extends ConsumerState<ComposePage> {
  List<Map<String, dynamic>> _projects = const [];
  bool _composeAvailable = true;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _fetch();
  }

  Future<void> _fetch({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/docker/compose/projects');
      if (!mounted) return;
      setState(() {
        _composeAvailable = d['composeAvailable'] == true;
        _projects = ((d['projects'] as List?) ?? const [])
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _projects.isNotEmpty) {
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _refresh() => _fetch(silent: _projects.isNotEmpty);

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  /// 操作类任务提交后的提示:附「查看」action 跳任务详情全屏页。
  void _toastWithTask(String msg, int? taskId) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(msg),
        action: taskId == null
            ? null
            : SnackBarAction(
                label: '查看',
                onPressed: () {
                  if (!mounted) return;
                  pushRoot<void>(
                      context, (_) => TaskDetailPage(taskId: taskId));
                },
              ),
      ));
  }

  Future<void> _openCreate() async {
    await pushRoot<void>(context, (_) => const ComposeFormPage());
    await _refresh();
  }

  Future<void> _showActions(Map<String, dynamic> p) async {
    final name = (p['name'] ?? '').toString();
    final isPanel = p['source'] == 'panel';
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (_) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(name,
                  style: const TextStyle(
                      fontSize: 15, fontWeight: FontWeight.w600),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
            ),
            _sheetTile(Icons.play_arrow_rounded, '启动(up)', 'up'),
            _sheetTile(Icons.stop_rounded, '停止(stop)', 'stop'),
            _sheetTile(Icons.delete_sweep_outlined, '销毁(down)', 'down'),
            if (isPanel) ...[
              _sheetTile(Icons.edit_outlined, '编辑', 'edit'),
              ListTile(
                leading:
                    Icon(Icons.delete_outline, color: context.panel.error),
                title: Text('删除',
                    style: TextStyle(
                        color: context.panel.error, fontSize: 15)),
                onTap: () => Navigator.of(context).pop('remove'),
              ),
            ],
            const SizedBox(height: 8),
          ],
        ),
      ),
    );
    if (action == null || !mounted) return;
    switch (action) {
      case 'edit':
        await pushRoot<void>(
            context, (_) => ComposeFormPage(editing: name));
        await _refresh();
      case 'remove':
        await _remove(p);
      default:
        await _operate(p, action);
    }
  }

  Widget _sheetTile(IconData icon, String label, String action) {
    return ListTile(
      leading: Icon(icon, size: 22, color: context.panel.textPrimary),
      title: Text(label, style: const TextStyle(fontSize: 15)),
      onTap: () => Navigator.of(context).pop(action),
    );
  }

  Future<void> _operate(Map<String, dynamic> p, String operation) async {
    final name = (p['name'] ?? '').toString();
    try {
      final res = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
            '/docker/compose/$name/operations',
            body: {'operation': operation},
          );
      if (!mounted) return;
      _toastWithTask('任务已提交', (res['taskId'] as num?)?.toInt());
      await _refresh();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  Future<void> _remove(Map<String, dynamic> p) async {
    final name = (p['name'] ?? '').toString();
    final ok = await ConfirmSheet.show(
      context,
      title: '确定删除编排「$name」?将执行 docker compose down 并删除编排文件,不可恢复',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete<Map<String, dynamic>>('/docker/compose/$name');
      if (!mounted) return;
      _toast('编排已删除');
      await _refresh();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('容器编排'),
        actions: [
          IconButton(
            tooltip: '新建编排',
            icon: const Icon(Icons.add, size: 24),
            onPressed: _openCreate,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _projects.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final showWarn = !_composeAvailable && _error == null;
    final Widget child;
    if (_projects.isEmpty) {
      // 空态/错误态:WarnBar 置顶 + 占位(保持可下拉刷新)
      final Widget placeholder = _error != null
          ? ErrorRetry(message: _error!, onRetry: _refresh)
          : const EmptyState(text: '暂无编排项目');
      child = ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          if (showWarn)
            const WarnBar(text: 'docker compose 不可用,仅显示面板托管项目'),
          Padding(
              padding: const EdgeInsets.only(top: 140), child: placeholder),
        ],
      );
    } else {
      child = ListView.separated(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        itemCount: _projects.length + (showWarn ? 1 : 0),
        separatorBuilder: (_, _) => const SizedBox(height: 10),
        itemBuilder: (_, i) {
          if (showWarn && i == 0) {
            return const WarnBar(text: 'docker compose 不可用,仅显示面板托管项目');
          }
          return _projectCard(_projects[showWarn ? i - 1 : i]);
        },
      );
    }

    return RefreshIndicator(onRefresh: _refresh, child: child);
  }

  Widget _projectCard(Map<String, dynamic> p) {
    final name = (p['name'] ?? '').toString();
    final status = (p['status'] ?? '').toString();
    final isPanel = p['source'] == 'panel';
    final configFiles = ((p['configFiles'] as List?) ?? const [])
        .whereType<String>()
        .toList();

    return PanelCard(
      onTap: () => _showActions(p),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(name,
                    style: monoStyle(
                        fontSize: 14,
                        weight: FontWeight.w600,
                        color: context.panel.textPrimary),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
              ),
              const SizedBox(width: 8),
              _sourceChip(isPanel),
            ],
          ),
          const SizedBox(height: 6),
          Text(status.isEmpty ? '--' : status,
              style: monoStyle(fontSize: 12.5, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          const SizedBox(height: 6),
          Text(
            configFiles.isEmpty ? '--' : configFiles.join(', '),
            style: monoStyle(fontSize: 12, color: context.panel.textMuted),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ],
      ),
    );
  }

  /// 来源 chip:面板托管(主色)/ 外部(灰)。
  Widget _sourceChip(bool isPanel) {
    final color = isPanel ? context.panel.primary : context.panel.stopped;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(isPanel ? '面板托管' : '外部',
          style: TextStyle(fontSize: 12, height: 1.3, color: color)),
    );
  }
}
