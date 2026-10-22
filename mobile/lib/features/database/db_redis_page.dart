import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_redis_detail_page.dart';
import 'db_redis_models.dart';
import 'db_redis_server_form_page.dart';

/// Redis 引擎 pane(admin-only):实例列表,点击进详情(INFO 概览 + Key 浏览器)。
/// 普通用户整页「仅管理员可用」空态,不发任何请求;新建走壳 AppBar「+」。
class RedisServersPane extends ConsumerStatefulWidget {
  const RedisServersPane({super.key});

  @override
  ConsumerState<RedisServersPane> createState() => RedisServersPaneState();
}

class RedisServersPaneState extends ConsumerState<RedisServersPane> {
  List<RedisServer>? _servers;
  bool _loading = true;
  String? _error;
  int? _testingId; // 正在测试连接的实例 ID

  @override
  void initState() {
    super.initState();
    if (ref.read(isAdminProvider)) _load();
  }

  /// 供外壳在新建/编辑返回后刷新列表。
  void reload() => _load();

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/db/redis/servers');
      if (!mounted) return;
      setState(() {
        _servers = [
          for (final e in list) RedisServer.fromMap((e as Map).cast<String, dynamic>()),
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

  Future<void> _editServer(RedisServer s) async {
    final saved =
        await pushRoot<bool>(context, (_) => RedisServerFormPage(server: s));
    if (saved == true && mounted) _load();
  }

  /// 测试连接:POST /db/redis/servers/:id/test → {message}。
  Future<void> _test(RedisServer s) async {
    setState(() => _testingId = s.id);
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/db/redis/servers/${s.id}/test');
      if (!mounted) return;
      _snack(res['message'] as String? ?? '连接成功');
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    } finally {
      if (mounted) setState(() => _testingId = null);
    }
  }

  /// 删除:DELETE /db/redis/servers/:id(仅删面板记录,不动真实 Redis)。
  Future<void> _deleteServer(RedisServer s) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '删除实例「${s.name}」?\n仅删除面板记录,不影响真实 Redis 服务。',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete<dynamic>('/db/redis/servers/${s.id}');
      if (!mounted) return;
      _snack('已删除');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 连接信息:GET /db/redis/servers/:id/conn-info(admin,含明文密码),bottom sheet + 复制。
  Future<void> _showConnInfo(RedisServer s) async {
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/db/redis/servers/${s.id}/conn-info');
      if (!mounted) return;
      final info = RedisConnInfo.fromMap(d);
      await showModalBottomSheet<void>(
        context: context,
        builder: (sheetContext) => SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 8),
                  child: Text(
                    '连接信息 · ${s.name}',
                    textAlign: TextAlign.center,
                    style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                  ),
                ),
                const SizedBox(height: 8),
                _connRow('主机', info.host, sheetContext),
                _connRow('端口', '${info.port}', sheetContext),
                _connRow('密码', info.password, sheetContext),
                if (info.dockerHost != null)
                  _connRow('Docker 网络地址', info.dockerHost!, sheetContext),
                if (info.externalHost != null)
                  _connRow('外部地址', info.externalHost!, sheetContext),
              ],
            ),
          ),
        ),
      );
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  Widget _connRow(String label, String value, BuildContext sheetContext) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Row(
        children: [
          SizedBox(
            width: 110,
            child: Text(label, style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
          ),
          Expanded(
            child: Text(
              value,
              style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ),
          SizedBox(
            width: 32,
            height: 28,
            child: IconButton(
              tooltip: '复制',
              icon: Icon(Icons.copy_outlined, size: 16, color: context.panel.textMuted),
              padding: EdgeInsets.zero,
              visualDensity: VisualDensity.compact,
              onPressed: () {
                Clipboard.setData(ClipboardData(text: value));
                Navigator.pop(sheetContext);
                _snack('已复制$label');
              },
            ),
          ),
        ],
      ),
    );
  }

  /// 修改实例密码:PUT /db/redis/servers/:id/password(admin);空密码 = 取消密码。
  Future<void> _changePassword(RedisServer s) async {
    final passwordCtrl = TextEditingController();
    var ok = false;
    var message = '密码已更新';
    await FormSheet.show(
      context,
      title: '修改实例密码 · ${s.name}',
      submitLabel: '修改',
      children: [
        TextFormField(
          controller: passwordCtrl,
          obscureText: true,
          style: const TextStyle(fontSize: 14),
          decoration: const InputDecoration(hintText: '新密码(留空 = 取消密码)'),
          validator: redisPasswordValidator,
        ),
      ],
      onSubmit: () async {
        final res = await ref.read(apiClientProvider).put<Map<String, dynamic>>(
              '/db/redis/servers/${s.id}/password',
              body: {'password': passwordCtrl.text},
            );
        ok = true;
        message = res['message'] as String? ?? message;
      },
    );
    if (!ok || !mounted) return;
    _snack(message);
  }

  Future<void> _serverActions(RedisServer s) async {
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
              leading: const Icon(Icons.network_check, size: 20),
              title: const Text('测试连接', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetContext, 'test'),
            ),
            ListTile(
              leading: const Icon(Icons.info_outline, size: 20),
              title: const Text('连接信息', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetContext, 'conn'),
            ),
            ListTile(
              leading: const Icon(Icons.password_outlined, size: 20),
              title: const Text('修改实例密码', style: TextStyle(fontSize: 14)),
              onTap: () => Navigator.pop(sheetContext, 'password'),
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
    switch (action) {
      case 'edit':
        await _editServer(s);
      case 'test':
        await _test(s);
      case 'conn':
        await _showConnInfo(s);
      case 'password':
        await _changePassword(s);
      case 'delete':
        await _deleteServer(s);
    }
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    if (!isAdmin) return const EmptyState(text: '仅管理员可用');
    return _listArea();
  }

  Widget _listArea() {
    if (_loading && _servers == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final servers = _servers;
    if (_error != null && servers == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (servers == null || servers.isEmpty) {
      return const EmptyState(text: '暂无 Redis 实例,点右上角 + 添加');
    }
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      itemCount: servers.length,
      separatorBuilder: (_, _) => const SizedBox(height: 12),
      itemBuilder: (context, i) => _card(servers[i]),
    );
  }

  Widget _card(RedisServer s) {
    return PanelCard(
      onTap: () async {
        await pushRoot<void>(context, (_) => RedisDetailPage(server: s));
        if (mounted) _load();
      },
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        s.name,
                        style: Theme.of(context).textTheme.titleMedium,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ),
                    const SizedBox(width: 8),
                    _kindChip(s.kind),
                  ],
                ),
                const SizedBox(height: 6),
                Text(
                  s.subtitle,
                  style: monoStyle(fontSize: 12.5, color: context.panel.textMuted),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                ),
                if (s.remark.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  Row(
                    children: [
                      Icon(Icons.notes_outlined, size: 14, color: context.panel.textMuted),
                      const SizedBox(width: 4),
                      Expanded(
                        child: Text(
                          s.remark,
                          style:
                              TextStyle(fontSize: 12, color: context.panel.textMuted),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                    ],
                  ),
                ],
              ],
            ),
          ),
          _testingId == s.id
              ? const Padding(
                  padding: EdgeInsets.all(12),
                  child: SizedBox(
                    width: 20,
                    height: 20,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                )
              : IconButton(
                  tooltip: '实例操作',
                  icon: Icon(Icons.more_vert, size: 20, color: context.panel.textMuted),
                  onPressed: () => _serverActions(s),
                ),
        ],
      ),
    );
  }

  /// kind 徽标:docker→Docker(主色)、remote→远程(灰)、local→本机(成功色)。
  Widget _kindChip(String kind) {
    final label = switch (kind) {
      'remote' => '远程',
      'local' => '本机',
      _ => 'Docker',
    };
    final color = switch (kind) {
      'remote' => context.panel.stopped,
      'local' => context.panel.success,
      _ => context.panel.primary,
    };
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(label, style: TextStyle(fontSize: 12, height: 1.3, color: color)),
    );
  }
}
