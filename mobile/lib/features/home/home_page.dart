import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/api/api_client.dart';
import '../../core/apps/app_entries.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import '../shell/main_shell.dart';

/// 首页:设备区 + 功能入口网格 + (admin)资源监控卡 / (普通用户)个人统计卡,
/// 系统信息卡对所有登录用户开放。
/// 个人抽屉挂在外层 MainShell Scaffold(全高不被底栏遮挡),头像经
/// [mainShellScaffoldKey] 打开。
class HomePage extends ConsumerWidget {
  const HomePage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
          children: [
            _Header(
              onOpenDrawer: () =>
                  mainShellScaffoldKey.currentState?.openDrawer(),
            ),
            const SizedBox(height: 20),
            const _EntryGrid(),
            const SizedBox(height: 16),
            isAdmin ? const _OverviewCard() : const _MineCard(),
            const SizedBox(height: 16),
            const _SystemInfoCard(),
          ],
        ),
      ),
    );
  }
}

// --------------------------------------------------------------- 顶部设备区

class _Header extends ConsumerWidget {
  const _Header({required this.onOpenDrawer});

  final VoidCallback onOpenDrawer;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final isAdmin = ref.watch(isAdminProvider);
    final me = ref.watch(meProvider);
    final serverUrl = ref.watch(appStoreProvider).serverUrl;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            InkWell(
              onTap: onOpenDrawer,
              borderRadius: BorderRadius.circular(999),
              child: PanelAvatar(me.avatar, me.username ?? '', 40),
            ),
          ],
        ),
        const SizedBox(height: 14),
        Row(
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            // 标题区 / 服务器方块:点击均进服务器切换页(fnOS 同款交互)
            Expanded(
              child: InkWell(
                borderRadius: BorderRadius.circular(12),
                onTap: () => context.push('/servers'),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    _StatusLine(isAdmin: isAdmin, serverUrl: serverUrl),
                    const SizedBox(height: 4),
                    Row(
                      crossAxisAlignment: CrossAxisAlignment.baseline,
                      textBaseline: TextBaseline.alphabetic,
                      children: [
                        Text('LitePanel',
                            style: Theme.of(context)
                                .textTheme
                                .displaySmall
                                ?.copyWith(fontWeight: FontWeight.w700)),
                        const SizedBox(width: 8),
                        Text('›',
                            style: TextStyle(
                                fontSize: 22, color: context.panel.primary, fontWeight: FontWeight.w700)),
                      ],
                    ),
                  ],
                ),
              ),
            ),
            const SizedBox(width: 12),
            InkWell(
              borderRadius: BorderRadius.circular(14),
              onTap: () => context.push('/servers'),
              child: Container(
                width: 52,
                height: 52,
                decoration: BoxDecoration(
                  color: context.panel.inputFill,
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: context.panel.cardBorder),
                ),
                child: Icon(Icons.dns_outlined,
                    color: context.panel.primary, size: 26),
              ),
            ),
          ],
        ),
      ],
    );
  }
}

class _StatusLine extends ConsumerStatefulWidget {
  const _StatusLine({required this.isAdmin, required this.serverUrl});

  final bool isAdmin;
  final String? serverUrl;

  @override
  ConsumerState<_StatusLine> createState() => _StatusLineState();
}

class _StatusLineState extends ConsumerState<_StatusLine> {
  String? _hostname;

  @override
  void initState() {
    super.initState();
    if (widget.isAdmin) _loadHostname();
  }

  @override
  void didUpdateWidget(_StatusLine oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.isAdmin && !oldWidget.isAdmin) _loadHostname();
  }

  Future<void> _loadHostname() async {
    try {
      final info = await ref.read(apiClientProvider).get<Map<String, dynamic>>('/system/info');
      if (mounted) setState(() => _hostname = info['hostname'] as String?);
    } catch (_) {
      // 降级:保持"已连接"
    }
  }

  @override
  Widget build(BuildContext context) {
    String text;
    if (widget.isAdmin) {
      final host = _hostname;
      text = host != null ? '在线 | $host' : '已连接';
    } else {
      final authority = Uri.tryParse(widget.serverUrl ?? '')?.authority ?? '';
      text = authority.isNotEmpty ? '已连接 | $authority' : '已连接';
    }
    return Text(text, style: TextStyle(fontSize: 12, color: context.panel.textMuted));
  }
}

// --------------------------------------------------------------- 入口网格

class _EntryGrid extends ConsumerWidget {
  const _EntryGrid();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final isAdmin = ref.watch(isAdminProvider);
    final ids = ref.watch(homeAppsProvider);
    final visible = <AppEntry>[];
    for (final id in ids) {
      final e = entryById(id);
      if (e == null) continue;
      if (e.adminOnly && !isAdmin) continue;
      visible.add(e);
    }
    return GridView.count(
      crossAxisCount: 5,
      shrinkWrap: true,
      physics: const NeverScrollableScrollPhysics(),
      mainAxisSpacing: 16,
      crossAxisSpacing: 8,
      childAspectRatio: 0.86,
      children: [
        // 互斥规则下首页应用永不固定底栏,直接全屏 push 其路由。
        for (final e in visible)
          IconTile(
            icon: e.icon,
            label: e.label,
            color: e.color,
            size: 44,
            onTap: () {
              final route = e.route;
              if (route != null) context.push(route);
            },
          ),
        IconTile(
          icon: Icons.grid_view_rounded,
          label: '更多',
          color: context.panel.primary,
          size: 44,
          onTap: () => context.push('/all-apps'),
        ),
      ],
    );
  }
}

// --------------------------------------------------------------- 资源监控(admin)

class _Overview {
  _Overview._(Map<String, dynamic> d)
      : cpuPercent = (d['cpu']?['percent'] as num?)?.toDouble() ?? 0,
        memPercent = (d['mem']?['percent'] as num?)?.toDouble() ?? 0,
        memUsed = (d['mem']?['used'] as num?)?.toInt() ?? 0,
        memTotal = (d['mem']?['total'] as num?)?.toInt() ?? 0,
        diskPercent = (d['disk']?['percent'] as num?)?.toDouble() ?? 0,
        load1 = (d['load']?['load1'] as num?)?.toDouble() ?? 0,
        uptime = (d['uptime'] as num?)?.toInt() ?? 0,
        rxTotal = (d['net']?['rxTotal'] as num?)?.toInt() ?? 0,
        txTotal = (d['net']?['txTotal'] as num?)?.toInt() ?? 0;

  final double cpuPercent;
  final double memPercent;
  final int memUsed;
  final int memTotal;
  final double diskPercent;
  final double load1;
  final int uptime;
  final int rxTotal;
  final int txTotal;
}

class _OverviewCard extends ConsumerStatefulWidget {
  const _OverviewCard();

  @override
  ConsumerState<_OverviewCard> createState() => _OverviewCardState();
}

class _OverviewCardState extends ConsumerState<_OverviewCard> {
  static const _interval = Duration(seconds: 5);
  Timer? _timer;
  _Overview? _data;
  bool _loading = true;
  String? _error;

  // 网络速率:两次采样差值 ÷ 间隔
  int? _prevRx;
  int? _prevTx;
  DateTime? _prevAt;
  String? _downRate; // null → 首帧显示 --
  String? _upRate;

  @override
  void initState() {
    super.initState();
    _fetch();
    _timer = Timer.periodic(_interval, (_) => _fetch());
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  Future<void> _fetch() async {
    final at = DateTime.now();
    try {
      final d = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
            '/dashboard/overview',
          );
      if (!mounted) return;
      final o = _Overview._(d);
      final prevAt = _prevAt;
      if (_prevRx != null && _prevTx != null && prevAt != null) {
        final dt = at.difference(prevAt).inMilliseconds / 1000;
        if (dt > 0) {
          final down = ((o.rxTotal - _prevRx!) / dt).round().clamp(0, 1 << 40);
          final up = ((o.txTotal - _prevTx!) / dt).round().clamp(0, 1 << 40);
          setState(() {
            _downRate = byteRate(down);
            _upRate = byteRate(up);
          });
        }
      }
      _prevRx = o.rxTotal;
      _prevTx = o.txTotal;
      _prevAt = at;
      setState(() {
        _data = o;
        _loading = false;
        _error = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : '采样失败';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    // 点击整卡进资源管理页(运行状态 + 进程管理)
    return InkWell(
      borderRadius: BorderRadius.circular(16),
      onTap: () => context.push('/resources'),
      child: PanelCard(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const SectionTitle(icon: Icons.monitor_heart_outlined, title: '资源监控'),
            const SizedBox(height: 16),
            _body(),
          ],
        ),
      ),
    );
  }

  Widget _body() {
    final d = _data;
    if (_loading && d == null) {
      return const SizedBox(
        height: 170,
        child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
      );
    }
    if (_error != null && d == null) {
      return SizedBox(height: 170, child: ErrorRetry(message: _error!, onRetry: _fetch));
    }
    if (d == null) return const SizedBox.shrink();

    final ringSize = (MediaQuery.of(context).size.width - 32 - 32 - 24) / 3;
    return Column(
      children: [
        Row(
          children: [
            _ring('CPU', d.cpuPercent, null, ringSize),
            const SizedBox(width: 12),
            _ring(
              '内存',
              d.memPercent,
              d.memTotal > 0 ? '${formatBytes(d.memUsed)} / ${formatBytes(d.memTotal)}' : null,
              ringSize,
            ),
            const SizedBox(width: 12),
            _ring('磁盘', d.diskPercent, null, ringSize),
          ],
        ),
        const SizedBox(height: 12),
        Row(
          children: [
            Expanded(
              child: StatMiniCard(title: '网络', lines: [
                ('↑', _upRate ?? '--'),
                ('↓', _downRate ?? '--'),
              ]),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: StatMiniCard(title: '负载', lines: [('load1', d.load1.toStringAsFixed(2))]),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: StatMiniCard(title: '运行时间', lines: [('', formatDuration(d.uptime))]),
            ),
          ],
        ),
      ],
    );
  }

  Widget _ring(String label, double percent, String? sub, double size) {
    return Column(
      children: [
        RingProgress(
          percent: percent,
          centerLabel: '${percent.round()}%',
          size: size,
        ),
        const SizedBox(height: 6),
        Text(label, style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
        if (sub != null)
          Text(sub,
              style: TextStyle(fontSize: 10, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis)
        else
          const SizedBox(height: 12),
      ],
    );
  }
}

// --------------------------------------------------------------- 个人统计(普通用户)

class _MineCard extends ConsumerStatefulWidget {
  const _MineCard();

  @override
  ConsumerState<_MineCard> createState() => _MineCardState();
}

class _MineCardState extends ConsumerState<_MineCard> {
  late Future<Map<String, dynamic>> _future;

  @override
  void initState() {
    super.initState();
    _future = _load();
  }

  Future<Map<String, dynamic>> _load() async {
    final res = await ref.read(apiClientProvider).get<Map<String, dynamic>>('/dashboard/mine');
    return (res['counts'] as Map?)?.cast<String, dynamic>() ?? const {};
  }

  void _retry() => setState(() => _future = _load());

  @override
  Widget build(BuildContext context) {
    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SectionTitle(icon: Icons.person_outline, title: '个人统计'),
          const SizedBox(height: 16),
          FutureBuilder<Map<String, dynamic>>(
            future: _future,
            builder: (context, snap) {
              if (snap.connectionState != ConnectionState.done) {
                return const SizedBox(
                  height: 120,
                  child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
                );
              }
              if (snap.hasError) {
                return SizedBox(
                  height: 120,
                  child: ErrorRetry(message: snap.error.toString(), onRetry: _retry),
                );
              }
              final c = snap.data ?? const {};
              int n(String k) => (c[k] as num?)?.toInt() ?? 0;
              return Row(
                children: [
                  _stat('应用数', n('apps')),
                  _stat('运行中', n('appsRunning')),
                  _stat('站点数', n('sites')),
                  _stat('进行中任务', n('tasksRunning')),
                ],
              );
            },
          ),
        ],
      ),
    );
  }

  Widget _stat(String label, int value) {
    return Expanded(
      child: Container(
        margin: EdgeInsets.only(right: label == '进行中任务' ? 0 : 8),
        padding: const EdgeInsets.symmetric(vertical: 14),
        decoration: BoxDecoration(
          color: context.panel.inputFill,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: context.panel.cardBorder),
        ),
        child: Column(
          children: [
            Text('$value', style: monoStyle(color: context.panel.textPrimary, fontSize: 22, weight: FontWeight.w600)),
            const SizedBox(height: 4),
            Text(label,
                style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
          ],
        ),
      ),
    );
  }
}

// --------------------------------------------------------------- 系统信息(全部用户)

/// 系统信息卡展示模型:字符串字段已做展示级容错(缺失/类型错 → '--'),
/// bootTime/uptime 保留原始秒值(null → 界面显示 '--')。
class SystemSummary {
  SystemSummary({
    required this.hostname,
    required this.distro,
    required this.kernel,
    required this.osArch,
    required this.ip,
    required this.panelVersion,
    required this.bootTime,
    required this.uptime,
  });

  final String hostname; // 主机名称
  final String distro; // 发行版本(platform+platformVersion,platform 空用 os)
  final String kernel; // 内核版本
  final String osArch; // 系统类型 `${os} · ${arch}`
  final String ip; // 主机地址
  final String panelVersion; // 面板版本(含 v 前缀)
  final int? bootTime; // 启动时间(Unix 秒)
  final int? uptime; // 运行时间(秒)
}

String _str(Object? v) => v is String ? v.trim() : '';

String _disp(String s) => s.isEmpty ? '--' : s;

int? _toInt(Object? v) => v is num ? v.toInt() : null;

/// GET /system/summary 的 data → 展示模型(字段缺失/类型错容错)。
SystemSummary parseSummary(Map<String, dynamic> d) {
  final platform = _str(d['platform']);
  final os = _str(d['os']);
  final arch = _str(d['arch']);
  final distro =
      platform.isNotEmpty ? '$platform ${_str(d['platformVersion'])}'.trim() : os;
  final pv = _str(d['panelVersion']);
  return SystemSummary(
    hostname: _disp(_str(d['hostname'])),
    distro: _disp(distro),
    kernel: _disp(_str(d['kernel'])),
    osArch: _disp([os, arch].where((e) => e.isNotEmpty).join(' · ')),
    ip: _disp(_str(d['ip'])),
    panelVersion: pv.isEmpty ? '--' : 'v$pv',
    bootTime: _toInt(d['bootTime']),
    uptime: _toInt(d['uptime']),
  );
}

/// 旧接口 GET /system/info(hostname/os/platform/platformVersion/kernel/arch/
/// panelVersion,无 ip/bootTime/uptime)→ 同模型,缺项界面显示 '--'。
SystemSummary parseSummaryFromInfo(Map<String, dynamic> d) => parseSummary({
      'hostname': d['hostname'],
      'os': d['os'],
      'platform': d['platform'],
      'platformVersion': d['platformVersion'],
      'kernel': d['kernel'],
      'arch': d['arch'],
      'panelVersion': d['panelVersion'],
    });

/// Unix 秒 → 本地 'yyyy-MM-dd HH:mm';null/非正数 → '--'。
String formatBootTime(int? unixSeconds) {
  final s = unixSeconds;
  if (s == null || s <= 0) return '--';
  final t = DateTime.fromMillisecondsSinceEpoch(s * 1000).toLocal();
  String p(int n) => n.toString().padLeft(2, '0');
  return '${t.year.toString().padLeft(4, '0')}-${p(t.month)}-${p(t.day)} '
      '${p(t.hour)}:${p(t.minute)}';
}

/// 系统信息卡(所有登录用户):一次拉取不轮询。优先 GET /system/summary;
/// 面板端未更新(404)时 admin 回退旧 GET /system/info,非 admin 提示
/// 「暂不支持,请更新面板端」。
class _SystemInfoCard extends ConsumerStatefulWidget {
  const _SystemInfoCard();

  @override
  ConsumerState<_SystemInfoCard> createState() => _SystemInfoCardState();
}

class _SystemInfoCardState extends ConsumerState<_SystemInfoCard> {
  late Future<SystemSummary> _future;

  @override
  void initState() {
    super.initState();
    _future = _load();
  }

  Future<SystemSummary> _load() async {
    final client = ref.read(apiClientProvider);
    final isAdmin = ref.read(isAdminProvider);
    try {
      return parseSummary(
        await client.get<Map<String, dynamic>>('/system/summary'),
      );
    } on ApiError catch (e) {
      if (e.code != 404) rethrow;
      // 旧面板端无 /system/summary:admin 走旧接口兜底,普通用户提示升级
      if (!isAdmin) throw ApiError(404, '暂不支持,请更新面板端');
      return parseSummaryFromInfo(
        await client.get<Map<String, dynamic>>('/system/info'),
      );
    }
  }

  void _retry() => setState(() => _future = _load());

  @override
  Widget build(BuildContext context) {
    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SectionTitle(icon: Icons.info_outline, title: '系统信息'),
          const SizedBox(height: 16),
          FutureBuilder<SystemSummary>(
            future: _future,
            builder: (context, snap) {
              if (snap.connectionState != ConnectionState.done) {
                return const SizedBox(
                  height: 120,
                  child: Center(child: CircularProgressIndicator(strokeWidth: 2)),
                );
              }
              if (snap.hasError) {
                return SizedBox(
                  height: 120,
                  child: ErrorRetry(message: snap.error.toString(), onRetry: _retry),
                );
              }
              final s = snap.data ?? parseSummary(const {});
              return Column(
                children: [
                  Row(
                    children: [
                      _field('主机名称', s.hostname),
                      _field('发行版本', s.distro),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Row(
                    children: [
                      _field('内核版本', s.kernel, mono: true),
                      _field('系统类型', s.osArch),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Row(
                    children: [
                      _field('主机地址', s.ip),
                      _field('启动时间', formatBootTime(s.bootTime)),
                    ],
                  ),
                  const SizedBox(height: 8),
                  Row(
                    children: [
                      _field('运行时间', s.uptime == null ? '--' : formatDuration(s.uptime!)),
                      _field('面板版本', s.panelVersion),
                    ],
                  ),
                ],
              );
            },
          ),
        ],
      ),
    );
  }

  /// 两列网格中的单个字段格:label muted + value(过长 ellipsis)。
  Widget _field(String label, String value, {bool mono = false}) {
    return Expanded(
      child: Container(
        margin: const EdgeInsets.only(right: 8),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        decoration: BoxDecoration(
          color: context.panel.inputFill,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: context.panel.cardBorder),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(label,
                style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
            const SizedBox(height: 4),
            Text(value,
                style: mono
                    ? monoStyle(color: context.panel.textPrimary, fontSize: 12)
                    : TextStyle(fontSize: 13, color: context.panel.textPrimary),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
          ],
        ),
      ),
    );
  }
}
