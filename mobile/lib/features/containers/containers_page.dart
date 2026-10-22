import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'container_share_sheet.dart';

/// 容器列表:下拉刷新;每容器一张卡(名称/镜像/状态/端口/归属);
/// 点卡片弹操作 sheet:启动/停止/重启/日志/共享管理(owner 或 admin)/删除。
class ContainersPage extends ConsumerStatefulWidget {
  const ContainersPage({super.key});

  @override
  ConsumerState<ContainersPage> createState() => _ContainersPageState();
}

class _ContainersPageState extends ConsumerState<ContainersPage> {
  List<Map<String, dynamic>> _containers = const [];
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
      final list =
          await ref.read(apiClientProvider).get<List<dynamic>>('/containers');
      if (!mounted) return;
      setState(() {
        _containers = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _containers.isNotEmpty) {
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _refresh() => _fetch(silent: _containers.isNotEmpty);

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  bool _canManage(Map<String, dynamic> c) {
    final me = ref.read(meProvider);
    final isAdmin = ref.read(isAdminProvider);
    if (isAdmin) return true;
    final owner = (c['owner'] ?? '').toString();
    return owner.isNotEmpty && owner == (me.username ?? '');
  }

  Future<void> _showActions(Map<String, dynamic> c) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (_) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            _sheetTile(Icons.play_arrow_rounded, '启动', 'start'),
            _sheetTile(Icons.stop_rounded, '停止', 'stop'),
            _sheetTile(Icons.refresh, '重启', 'restart'),
            _sheetTile(Icons.article_outlined, '查看日志', 'logs'),
            if (_canManage(c))
              _sheetTile(Icons.share_outlined, '共享管理', 'share'),
            ListTile(
              leading:
                  Icon(Icons.delete_outline, color: context.panel.error),
              title: Text('删除',
                  style: TextStyle(color: context.panel.error, fontSize: 15)),
              onTap: () => Navigator.of(context).pop('remove'),
            ),
            const SizedBox(height: 8),
          ],
        ),
      ),
    );
    if (action == null || !mounted) return;
    switch (action) {
      case 'logs':
        _openLogs(c);
      case 'share':
        await ContainerShareSheet.show(
          context,
          containerId: (c['id'] ?? '').toString(),
          containerName: (c['name'] ?? '').toString(),
        );
      default:
        await _operate(c, action);
    }
  }

  Widget _sheetTile(IconData icon, String label, String action) {
    return ListTile(
      leading: Icon(icon, size: 22, color: context.panel.textPrimary),
      title: Text(label, style: const TextStyle(fontSize: 15)),
      onTap: () => Navigator.of(context).pop(action),
    );
  }

  Future<void> _operate(Map<String, dynamic> c, String operation) async {
    if (operation == 'remove') {
      final ok = await ConfirmSheet.show(
        context,
        title: '确定删除容器「${c['name']}」?(docker rm -f)',
        danger: true,
        confirmLabel: '删除',
      );
      if (!ok || !mounted) return;
    }
    try {
      await ref.read(apiClientProvider).post<Map<String, dynamic>>(
            '/containers/${c['id']}/operations',
            body: {'operation': operation},
          );
      if (!mounted) return;
      _toast(const {
        'start': '已启动',
        'stop': '已停止',
        'restart': '已重启',
        'remove': '已删除',
      }[operation] ?? '操作成功');
      await _refresh();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  void _openLogs(Map<String, dynamic> c) {
    final api = ref.read(apiClientProvider);
    final id = (c['id'] ?? '').toString();
    final name = (c['name'] ?? '').toString();
    pushRoot<void>(context, (_) => LogViewPage(
        title: '日志 · $name',
        initialLines: api
            .get<String>('/containers/$id/logs', query: const {'tail': 200})
            .then(_splitLines),
      ),
    );
  }

  static List<String> _splitLines(String text) {
    final lines = text.split('\n');
    while (lines.isNotEmpty && lines.last.isEmpty) {
      lines.removeLast();
    }
    return lines;
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('容器'),
        automaticallyImplyLeading: false,
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _containers.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final ListView list = ListView.separated(
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      itemCount: _containers.length,
      separatorBuilder: (_, _) => const SizedBox(height: 10),
      itemBuilder: (_, i) => _containerCard(_containers[i]),
    );

    Widget child = list;
    if (_containers.isEmpty) {
      final Widget placeholder = _error != null
          ? ErrorRetry(message: _error!, onRetry: _refresh)
          : const EmptyState(text: '未检测到 Docker 或暂无容器');
      child = ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        children: [
          Padding(padding: const EdgeInsets.only(top: 140), child: placeholder),
        ],
      );
    }

    return RefreshIndicator(
      onRefresh: _refresh,
      child: child,
    );
  }

  Widget _containerCard(Map<String, dynamic> c) {
    final name = (c['name'] ?? '').toString();
    final image = (c['image'] ?? '').toString();
    final state = (c['state'] ?? '').toString();
    final status = (c['status'] ?? '').toString();
    final ports = (c['ports'] ?? '').toString();
    final owner = (c['owner'] ?? '').toString();
    final shared = c['shared'] == true;

    return PanelCard(
      onTap: () => _showActions(c),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(name,
                    style: Theme.of(context).textTheme.titleMedium,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
              ),
              if (shared) ...[
                const SizedBox(width: 6),
                Container(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                  decoration: BoxDecoration(
                    color: context.panel.primary.withValues(alpha: 0.14),
                    borderRadius: BorderRadius.circular(999),
                  ),
                  child: Text('共享',
                      style: TextStyle(
                          fontSize: 12, height: 1.3, color: context.panel.primary)),
                ),
              ],
              const SizedBox(width: 8),
              _stateChip(state, status),
            ],
          ),
          const SizedBox(height: 6),
          Text(image.isEmpty ? '--' : image,
              style: monoStyle(fontSize: 12.5, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          const SizedBox(height: 6),
          Row(
            children: [
              Expanded(
                child: Text(
                  ports.isEmpty ? '无端口映射' : ports,
                  style:
                      monoStyle(fontSize: 12, color: context.panel.textMuted),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              if (owner.isNotEmpty) ...[
                const SizedBox(width: 8),
                Icon(Icons.person_outline,
                    size: 13, color: context.panel.textMuted),
                const SizedBox(width: 3),
                Text(owner,
                    style: TextStyle(
                        fontSize: 12, color: context.panel.textMuted)),
              ],
            ],
          ),
        ],
      ),
    );
  }

  /// 状态文本取 status(如「Up 2 hours」),颜色由 state 决定(running 绿/exited 灰)。
  Widget _stateChip(String state, String status) {
    final color = state == 'running'
        ? context.panel.success
        : state == 'paused'
            ? context.panel.pending
            : context.panel.stopped;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 5),
          Text(status.isEmpty ? state : status,
              style: TextStyle(fontSize: 12, height: 1.3, color: color)),
        ],
      ),
    );
  }
}
