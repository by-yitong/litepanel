import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import '../containers/container_card.dart';
import '../containers/containers_page.dart';
import '../containers/create_container_page.dart';
import '../tasks/task_detail_page.dart';
import '../tasks/task_labels.dart';
import 'compose_form_page.dart';
import 'compose_page.dart';
import 'docker_overview_models.dart';
import 'docker_settings_page.dart';

/// Docker 集中主页(底部 tab「Docker」分支 + 顶层 /containers 全屏路由):
/// 概览统计卡(容器 / Compose)+ 资源环 + 进行中任务 + 容器列表。
/// 数据各自独立容错:单接口失败只影响对应区块;Compose(仅 admin)
/// 请求失败/403 时隐藏 Compose 卡;下拉刷新全量重拉。
class DockerHubPage extends ConsumerStatefulWidget {
  const DockerHubPage({super.key});

  @override
  ConsumerState<DockerHubPage> createState() => _DockerHubPageState();
}

class _DockerHubPageState extends ConsumerState<DockerHubPage> {
  List<Map<String, dynamic>> _containers = const [];
  bool _containersLoading = true;
  String? _containersError;

  Map<String, dynamic>? _overview;
  bool _overviewLoading = true;
  String? _overviewError;

  List<Map<String, dynamic>> _tasks = const [];

  List<Map<String, dynamic>> _composeProjects = const [];
  bool _composeLoading = true;
  bool _composeHidden = false; // 非 admin 或请求失败(含 403)→ 隐藏 Compose 卡

  @override
  void initState() {
    super.initState();
    _fetchAll();
  }

  Future<void> _fetchAll() {
    return Future.wait([
      _fetchContainers(),
      _fetchOverview(),
      _fetchTasks(),
      if (ref.read(isAdminProvider)) _fetchCompose(),
    ]);
  }

  Future<void> _fetchContainers({bool silent = false}) async {
    try {
      final list =
          await ref.read(apiClientProvider).get<List<dynamic>>('/containers');
      if (!mounted) return;
      setState(() {
        _containers = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _containersLoading = false;
        _containersError = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _containersLoading = false;
        if (!silent) _containersError = e is ApiError ? e.message : e.toString();
      });
    }
  }

  Future<void> _fetchOverview() async {
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/dashboard/overview');
      if (!mounted) return;
      setState(() {
        _overview = d;
        _overviewLoading = false;
        _overviewError = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _overviewLoading = false;
        _overviewError = e is ApiError ? e.message : e.toString();
      });
    }
  }

  /// 进行中任务 = running + pending 两次并行请求合并,
  /// 过滤 Docker 相关类型后按 id 降序,界面最多展示 5 条。
  Future<void> _fetchTasks() async {
    final api = ref.read(apiClientProvider);
    try {
      final results = await Future.wait([
        api.get<Map<String, dynamic>>('/tasks',
            query: const {'status': 'running', 'pageSize': 50}),
        api.get<Map<String, dynamic>>('/tasks',
            query: const {'status': 'pending', 'pageSize': 50}),
      ]);
      if (!mounted) return;
      final items = <Map<String, dynamic>>[];
      for (final r in results) {
        final raw = r['items'];
        if (raw is! List) continue;
        items.addAll(raw
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .where((t) => kDockerTaskTypes.contains((t['type'] ?? '').toString())));
      }
      items.sort((a, b) =>
          ((b['id'] as num?) ?? 0).compareTo((a['id'] as num?) ?? 0));
      setState(() => _tasks = items);
    } catch (_) {
      // 任务失败不影响整页,进行中卡隐藏
      if (!mounted) return;
      setState(() => _tasks = const []);
    }
  }

  /// Compose 项目(仅 admin;失败/403 → 隐藏卡)。
  Future<void> _fetchCompose() async {
    try {
      final res = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/docker/compose/projects');
      if (!mounted) return;
      final raw = res['projects'];
      setState(() {
        _composeProjects = raw is List
            ? raw
                .whereType<Map>()
                .map((m) => m.cast<String, dynamic>())
                .toList()
            : const [];
        _composeLoading = false;
        _composeHidden = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _composeLoading = false;
        _composeHidden = true;
      });
    }
  }

  int _countGroup(ContainerStateGroup g) => _containers
      .where((c) => groupContainerState((c['state'] ?? '').toString()) == g)
      .length;

  int get _composeRunningCount => _composeProjects
      .where((p) => composeStatusIsRunning(p['status'] as String?))
      .length;

  // --------------------------------------------------------------- UI

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(
        title: const Text('Docker'),
        automaticallyImplyLeading: false,
        actions: [
          if (isAdmin)
            IconButton(
              tooltip: 'Docker 设置',
              icon: const Icon(Icons.settings_outlined),
              onPressed: () => pushRoot<void>(
                  context, (_) => const DockerSettingsPage()),
            ),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: _fetchAll,
        child: ListView(
          physics: const AlwaysScrollableScrollPhysics(),
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
          children: [
            _statsRow(isAdmin),
            const SizedBox(height: 12),
            _resourceCard(),
            if (_tasks.isNotEmpty) ...[
              const SizedBox(height: 12),
              _tasksCard(),
            ],
            const SizedBox(height: 16),
            const SectionTitle(icon: Icons.view_in_ar_outlined, title: '容器列表'),
            const SizedBox(height: 8),
            ..._containerListSection(),
          ],
        ),
      ),
    );
  }

  // --------------------------------------------------------------- 统计行

  Widget _statsRow(bool isAdmin) {
    final containerCard = Expanded(child: _containerStatCard());
    final composeVisible = isAdmin && !_composeHidden;
    if (!composeVisible) {
      // 非 admin(或 Compose 不可用)时容器卡独占整行
      return Row(children: [containerCard]);
    }
    return Row(
      children: [
        containerCard,
        const SizedBox(width: 12),
        Expanded(child: _composeStatCard()),
      ],
    );
  }

  Widget _statCardHeader(String title, VoidCallback onAdd) {
    return Row(
      children: [
        Expanded(
          child: Text(title,
              style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
        ),
        SizedBox(
          width: 30,
          height: 30,
          child: IconButton(
            tooltip: '新建',
            padding: EdgeInsets.zero,
            iconSize: 22,
            icon: const Icon(Icons.add),
            color: context.panel.primary,
            onPressed: onAdd,
          ),
        ),
      ],
    );
  }

  Widget _miniItem(String label, int count, Color color) {
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Container(
          width: 6,
          height: 6,
          decoration: BoxDecoration(color: color, shape: BoxShape.circle),
        ),
        const SizedBox(width: 4),
        Text('$label $count',
            style: TextStyle(fontSize: 12, height: 1.3, color: color)),
      ],
    );
  }

  Widget _containerStatCard() {
    return PanelCard(
      onTap: () => pushRoot<void>(context, (_) => const ContainersPage()),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _statCardHeader(
            '容器数量',
            () => pushRoot<void>(
                context, (_) => const CreateContainerPage()),
          ),
          const SizedBox(height: 2),
          Text(
            _containersLoading ? '--' : '${_containers.length}',
            style: Theme.of(context).textTheme.headlineSmall,
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              _miniItem('运行中', _countGroup(ContainerStateGroup.running),
                  context.panel.success),
              const SizedBox(width: 12),
              _miniItem('异常', _countGroup(ContainerStateGroup.abnormal),
                  context.panel.error),
              const SizedBox(width: 12),
              _miniItem('未使用', _countGroup(ContainerStateGroup.idle),
                  context.panel.stopped),
            ],
          ),
        ],
      ),
    );
  }

  Widget _composeStatCard() {
    final running = _composeRunningCount;
    return PanelCard(
      onTap: () => pushRoot<void>(context, (_) => const ComposePage()),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _statCardHeader(
            'Compose',
            () => pushRoot<void>(
                context, (_) => const ComposeFormPage()),
          ),
          const SizedBox(height: 2),
          Text(
            _composeLoading ? '--' : '${_composeProjects.length}',
            style: Theme.of(context).textTheme.headlineSmall,
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              _miniItem('运行中', running, context.panel.success),
              const SizedBox(width: 12),
              _miniItem('未运行', _composeProjects.length - running,
                  context.panel.stopped),
            ],
          ),
        ],
      ),
    );
  }

  // --------------------------------------------------------------- 资源卡

  double _num(Map<String, dynamic> d, String section, String key) {
    final s = d[section];
    if (s is! Map) return 0;
    return (s[key] as num?)?.toDouble() ?? 0;
  }

  int _int(Map<String, dynamic> d, String section, String key) {
    final s = d[section];
    if (s is! Map) return 0;
    return (s[key] as num?)?.toInt() ?? 0;
  }

  Widget _resourceCard() {
    Widget body;
    final d = _overview;
    if (_overviewLoading && d == null) {
      body = const SizedBox(
        height: 150,
        child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
      );
    } else if (_overviewError != null && d == null) {
      body = SizedBox(
          height: 150,
          child: ErrorRetry(message: _overviewError!, onRetry: _fetchOverview));
    } else if (d == null) {
      body = const SizedBox.shrink();
    } else {
      final cpu = _num(d, 'cpu', 'percent');
      final memPercent = _num(d, 'mem', 'percent');
      final memUsed = _int(d, 'mem', 'used');
      final memTotal = _int(d, 'mem', 'total');
      final rx = _int(d, 'net', 'rxTotal');
      final tx = _int(d, 'net', 'txTotal');
      body = Row(
        crossAxisAlignment: CrossAxisAlignment.center,
        children: [
          Expanded(
            child: _ringColumn('CPU', cpu, null),
          ),
          Expanded(
            child: _ringColumn(
              '内存',
              memPercent,
              memTotal > 0
                  ? '${formatBytes(memUsed)} / ${formatBytes(memTotal)}'
                  : null,
            ),
          ),
          Expanded(child: _netColumn(rx, tx)),
        ],
      );
    }
    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SectionTitle(icon: Icons.monitor_heart_outlined, title: '资源'),
          const SizedBox(height: 14),
          body,
        ],
      ),
    );
  }

  Widget _ringColumn(String label, double percent, String? subLabel) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        RingProgress(
          percent: percent,
          centerLabel: '${percent.round()}%',
          subLabel: subLabel,
          size: 72,
        ),
        const SizedBox(height: 8),
        Text(label,
            style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
      ],
    );
  }

  Widget _netColumn(int rx, int tx) {
    return Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(Icons.swap_vert, size: 20, color: context.panel.textMuted),
        const SizedBox(height: 8),
        Text('↓ ${formatBytes(rx)}',
            style: monoStyle(fontSize: 12, color: context.panel.textPrimary)),
        const SizedBox(height: 4),
        Text('↑ ${formatBytes(tx)}',
            style: monoStyle(fontSize: 12, color: context.panel.textPrimary)),
      ],
    );
  }

  // --------------------------------------------------------------- 进行中卡

  Widget _tasksCard() {
    final shown = _tasks.take(5).toList();
    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SectionTitle(icon: Icons.schedule, title: '进行中'),
          for (final t in shown)
            InkWell(
              // 从任务详情返回后重拉:任务可能已结束,避免残留旧的 running 行
              onTap: () async {
                await pushRoot<void>(
                  context,
                  (_) => TaskDetailPage(
                      taskId: ((t['id'] as num?) ?? 0).toInt()),
                );
                if (mounted) _fetchTasks();
              },
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 9),
                child: Row(
                  children: [
                    if ((t['status'] ?? '').toString() == 'running')
                      const SizedBox(
                          width: 16,
                          height: 16,
                          child:
                              CircularProgressIndicator(strokeWidth: 2))
                    else
                      Icon(Icons.hourglass_top,
                          size: 16, color: context.panel.pending),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Text(
                        '${taskTypeLabel((t['type'] ?? '').toString())} · ${(t['name'] ?? '').toString()}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                            fontSize: 13.5, color: context.panel.textPrimary),
                      ),
                    ),
                    const SizedBox(width: 6),
                    Icon(Icons.chevron_right,
                        size: 18, color: context.panel.textMuted),
                  ],
                ),
              ),
            ),
        ],
      ),
    );
  }

  // --------------------------------------------------------------- 容器列表区

  List<Widget> _containerListSection() {
    if (_containersLoading) {
      return const [
        SizedBox(
          height: 120,
          child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
        ),
      ];
    }
    if (_containers.isEmpty) {
      final Widget placeholder = _containersError != null
          ? ErrorRetry(
              message: _containersError!,
              onRetry: () => _fetchContainers(),
            )
          : const EmptyState(text: '未检测到 Docker 或暂无容器');
      return [
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 40),
          child: placeholder,
        ),
      ];
    }
    return [
      for (final c in _containers)
        Padding(
          padding: const EdgeInsets.only(bottom: 10),
          child: ContainerCard(
            container: c,
            onChanged: () => _fetchContainers(silent: true),
          ),
        ),
    ];
  }
}
