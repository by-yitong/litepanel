import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/storage/panel_server.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';
import '../scan/scan_page.dart';

/// 服务器管理:仪表盘卡片列表(名称/地址/备注/徽标/指标圆环),点卡切换
/// (切换前先 /auth/me 校验),长按弹操作层(编辑信息/删除);AppBar 提供
/// 扫码接入与排序(会话级)。指标经每台服务器自己的 token 拉 /dashboard/overview。
class ServersPage extends ConsumerStatefulWidget {
  const ServersPage({super.key});

  @override
  ConsumerState<ServersPage> createState() => _ServersPageState();
}

class _ServersPageState extends ConsumerState<ServersPage> {
  /// id → 是否存有 token(需要重登 = false)
  Map<String, bool> _tokenPresence = {};
  /// 校验失败被标记需要重新登录的服务器 id(会话级)
  final Set<String> _needsRelogin = {};
  String? _switchingId;
  /// id → 指标快照(无 token / 请求失败 = null)
  Map<String, ServerMetrics?> _metrics = {};
  bool _metricsLoaded = false; // 首次拉取完成前显示「获取指标…」
  ServerSortMode _sortMode = ServerSortMode.added;

  @override
  void initState() {
    super.initState();
    _refreshTokens();
    _refreshMetrics();
  }

  Future<void> _refreshAll() => Future.wait([_refreshTokens(), _refreshMetrics()]);

  Future<void> _refreshTokens() async {
    final store = ref.read(appStoreProvider);
    final ids = store.servers.map((s) => s.id).toList();
    final presence = <String, bool>{};
    for (final id in ids) {
      presence[id] = await store.hasServerToken(id);
    }
    if (!mounted) return;
    setState(() => _tokenPresence = presence);
  }

  /// 并行拉全部服务器指标,单台失败不影响其他(记 null)。
  Future<void> _refreshMetrics() async {
    final store = ref.read(appStoreProvider);
    final entries = await Future.wait(store.servers.map((s) async {
      final token = await store.readServerToken(s.id);
      if (token == null || token.isEmpty) {
        return MapEntry<String, ServerMetrics?>(s.id, null);
      }
      try {
        final d = await ApiClient.requestServer(s.url, 'GET', '/dashboard/overview',
            bearer: token);
        return MapEntry<String, ServerMetrics?>(
            s.id, d.isEmpty ? null : parseServerMetrics(d));
      } catch (_) {
        return MapEntry<String, ServerMetrics?>(s.id, null);
      }
    }));
    if (!mounted) return;
    setState(() {
      _metrics = Map.fromEntries(entries);
      _metricsLoaded = true;
    });
  }

  bool _needsReloginMark(PanelServer s, bool hasToken) =>
      !hasToken || _needsRelogin.contains(s.id);

  /// 切换前用该服务器自己的 token 校验登录态;成功才装入活跃会话。
  Future<void> _switchTo(PanelServer s) async {
    final store = ref.read(appStoreProvider);
    if (store.activeServerId == s.id) return;
    final token = await store.readServerToken(s.id);
    if (!mounted) return;
    setState(() => _switchingId = s.id);
    try {
      final me = await ApiClient.requestServer(s.url, 'GET', '/auth/me',
          bearer: (token != null && token.isNotEmpty) ? token : null);
      await store.upsertServer(s.copyWith(
        username: me['username'] as String?,
        role: me['role'] as String?,
      ));
      await store.switchServer(s.id);
      // 校验响应带最新头像:切换后立即就位(switchServer 已兜底清空,防串显)
      await store.setAvatar((me['avatar'] as String?) ?? '');
      _needsRelogin.remove(s.id);
      if (!mounted) return;
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(content: Text('已切换到 ${s.name}')));
    } catch (e) {
      _needsRelogin.add(s.id);
      if (!mounted) return;
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(
          content: Text('校验失败:${e is ApiError ? e.message : e.toString()},请重新登录该面板'),
        ));
    } finally {
      if (mounted) setState(() => _switchingId = null);
      await _refreshTokens();
    }
  }

  Future<void> _remove(PanelServer s) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '删除服务器「${s.name}」?',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    await ref.read(appStoreProvider).removeServer(s.id);
    _needsRelogin.remove(s.id);
    await _refreshTokens();
    if (!mounted) return;
    final store = ref.read(appStoreProvider);
    if (store.servers.isEmpty) {
      // 删空:活跃会话已被清空,回登录页
      context.go('/login');
      return;
    }
    setState(() {});
  }

  /// 长按弹操作层:编辑信息 / 删除。
  Future<void> _serverActions(PanelServer s) async {
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (sheetCtx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(s.name,
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w600),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
            ),
            ListTile(
              leading: const Icon(Icons.edit_outlined, size: 20),
              title: const Text('编辑信息', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetCtx, 'edit'),
            ),
            ListTile(
              leading: Icon(Icons.delete_outline, size: 20, color: context.panel.error),
              title: Text('删除', style: TextStyle(fontSize: 14, color: context.panel.error)),
              onTap: () => Navigator.pop(sheetCtx, 'delete'),
            ),
            const SizedBox(height: 6),
          ],
        ),
      ),
    );
    if (action == null || !mounted) return;
    switch (action) {
      case 'edit':
        await _editServer(s);
      case 'delete':
        await _remove(s);
    }
  }

  /// 编辑信息:名称(必填)+ 备注(可空,多行)。备注清空存 ''
  /// (copyWith 语义同 username/role,非 null 不能置回 null;展示侧 '' 视同无)。
  Future<void> _editServer(PanelServer s) async {
    final nameCtrl = TextEditingController(text: s.name);
    final remarkCtrl = TextEditingController(text: s.remark ?? '');
    await FormSheet.show(
      context,
      title: '编辑服务器',
      submitLabel: '保存',
      children: [
        TextFormField(
          controller: nameCtrl,
          decoration: const InputDecoration(labelText: '名称'),
          validator: (v) =>
              (v ?? '').trim().isEmpty ? '名称不能为空' : null,
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: remarkCtrl,
          maxLines: 3,
          decoration: const InputDecoration(hintText: '备注(可选)', labelText: '备注'),
        ),
      ],
      onSubmit: () async {
        final remark = remarkCtrl.text.trim();
        await ref.read(appStoreProvider).upsertServer(s.copyWith(
              name: nameCtrl.text.trim(),
              remark: remark.isEmpty ? '' : remark,
            ));
        if (mounted) setState(() {});
      },
    );
  }

  Future<void> _openScan() async {
    await pushRoot(context, (_) => const ScanPage());
    await _refreshAll();
    if (mounted) setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    final store = ref.read(appStoreProvider);
    final servers = store.servers;
    return Scaffold(
      appBar: AppBar(
        title: const Text('服务器管理'),
        actions: [
          IconButton(
            tooltip: '扫码接入',
            icon: const Icon(Icons.qr_code_scanner, size: 22),
            onPressed: _openScan,
          ),
          _sortMenu(),
          const SizedBox(width: 4),
        ],
      ),
      body: servers.isEmpty ? _empty(context) : _list(context, servers, store.activeServerId),
    );
  }

  Widget _sortMenu() {
    return PopupMenuButton<ServerSortMode>(
      tooltip: '排序',
      initialValue: _sortMode,
      position: PopupMenuPosition.under,
      icon: const Icon(Icons.sort, size: 22),
      onSelected: (m) => setState(() => _sortMode = m),
      itemBuilder: (_) => [
        for (final e in kServerSortLabels.entries)
          PopupMenuItem(
            value: e.key,
            child: Row(
              children: [
                Text(e.value, style: const TextStyle(fontSize: 13.5)),
                if (e.key == _sortMode) ...[
                  const SizedBox(width: 6),
                  Icon(Icons.check, size: 14, color: context.panel.primary),
                ],
              ],
            ),
          ),
      ],
    );
  }

  Widget _empty(BuildContext context) {
    return Center(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(Icons.dns_outlined, size: 48, color: context.panel.textMuted),
          const SizedBox(height: 12),
          Text('还没有保存的服务器', style: TextStyle(fontSize: 14, color: context.panel.textMuted)),
          const SizedBox(height: 16),
          FilledButton.icon(
            onPressed: _openScan,
            icon: const Icon(Icons.qr_code_scanner, size: 18),
            label: const Text('扫码接入'),
          ),
        ],
      ),
    );
  }

  Widget _list(BuildContext context, List<PanelServer> servers, String? activeId) {
    final sorted = sortServers(servers, _metrics, _sortMode);
    return RefreshIndicator(
      onRefresh: _refreshAll,
      child: ListView.builder(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        itemCount: sorted.length,
        itemBuilder: (context, i) {
          final s = sorted[i];
          final hasToken = _tokenPresence[s.id] ?? true;
          return Padding(
            padding: const EdgeInsets.only(bottom: 12),
            child: GestureDetector(
              onLongPress: () => _serverActions(s),
              child: PanelCard(
                // 点整卡 = 切换(活跃机/切换中不响应)
                onTap: (s.id == activeId || _switchingId != null) ? null : () => _switchTo(s),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(s.name,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: Theme.of(context).textTheme.titleMedium),
                        ),
                        if (s.id == activeId) _badge('当前', context.panel.primary),
                        if (_needsReloginMark(s, hasToken)) ...[
                          const SizedBox(width: 6),
                          _badge('需重新登录', context.panel.error),
                        ],
                        if (_switchingId == s.id) ...[
                          const SizedBox(width: 8),
                          const SizedBox(
                              width: 14,
                              height: 14,
                              child: CircularProgressIndicator(strokeWidth: 2)),
                        ],
                      ],
                    ),
                    const SizedBox(height: 6),
                    Text(s.url,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: monoStyle(fontSize: 12, color: context.panel.textMuted)),
                    if (s.remark != null && s.remark!.isNotEmpty) ...[
                      const SizedBox(height: 4),
                      Text('备注:${s.remark}',
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
                    ],
                    if (s.username != null && s.username!.isNotEmpty) ...[
                      const SizedBox(height: 4),
                      Text('账号:${s.username}',
                          style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
                    ],
                    const SizedBox(height: 12),
                    _metricsArea(_metrics[s.id]),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }

  /// 指标区:获取中 / 不可用 / 三个圆环 + 运行时长与负载。
  Widget _metricsArea(ServerMetrics? m) {
    if (!_metricsLoaded) {
      return Row(
        children: [
          SizedBox(
              width: 14, height: 14, child: CircularProgressIndicator(strokeWidth: 2)),
          SizedBox(width: 8),
          Text('获取指标…', style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
        ],
      );
    }
    if (m == null) {
      return Text('指标不可用', style: TextStyle(fontSize: 12, color: context.panel.textMuted));
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            _ring('CPU', m.cpuPercent, null),
            _ring(
              '内存',
              m.memPercent,
              m.memTotal > 0 ? '${formatBytes(m.memUsed)} / ${formatBytes(m.memTotal)}' : null,
            ),
            _ring('磁盘', m.diskPercent, null),
          ],
        ),
        const SizedBox(height: 12),
        Row(
          children: [
            Expanded(
              child: StatMiniCard(title: '运行时长', lines: [('', formatDuration(m.uptime))]),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: StatMiniCard(title: '负载', lines: [('load1', m.load1.toStringAsFixed(2))]),
            ),
          ],
        ),
      ],
    );
  }

  /// 单个指标圆环(仿首页 _OverviewCard 的 _ring,固定 52)。
  Widget _ring(String label, double percent, String? sub) {
    return SizedBox(
      width: 76,
      child: Column(
        children: [
          RingProgress(
            percent: percent,
            centerLabel: '${percent.round()}%',
            size: 52,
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
      ),
    );
  }

  Widget _badge(String text, Color color) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(text,
          style: TextStyle(fontSize: 11, height: 1.3, color: color)),
    );
  }
}
