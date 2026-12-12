import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_mysql_page.dart';
import 'db_pg_databases_page.dart';
import 'db_pg_models.dart';
import 'db_pg_server_form_page.dart';
import 'db_redis_page.dart';
import 'db_redis_server_form_page.dart';
import 'db_server_form_page.dart';
import 'db_sqlite_page.dart';

/// 数据库页:四引擎壳(AppBar「数据库」+ 一排引擎切换项,顺序固定)。
/// MySQL = db_mysql_page.dart(原服务器列表逻辑);PostgreSQL = 本文件服务器列表;
/// Redis = db_redis_page.dart(实例管理);SQLite = db_sqlite_page.dart(文件库,pane 内「+」建库)。
class DatabasePage extends ConsumerStatefulWidget {
  const DatabasePage({super.key});

  @override
  ConsumerState<DatabasePage> createState() => _DatabasePageState();
}

class _DatabasePageState extends ConsumerState<DatabasePage> {
  static const _engines = [
    (id: 'mysql', label: 'MySQL'),
    (id: 'pg', label: 'PostgreSQL'),
    (id: 'redis', label: 'Redis'),
    (id: 'sqlite', label: 'SQLite'),
  ];

  String _engine = 'mysql';
  final GlobalKey<MysqlServersPaneState> _mysqlKey = GlobalKey();
  final GlobalKey<_PgServersPaneState> _pgKey = GlobalKey();
  final GlobalKey<RedisServersPaneState> _redisKey = GlobalKey();

  /// 新建服务器(仅 admin 可见入口):按当前引擎打开对应表单,成功后刷新列表。
  Future<void> _add() async {
    final page = switch (_engine) {
      'pg' => const PgServerFormPage(),
      'redis' => const RedisServerFormPage(),
      _ => const ServerFormPage(),
    };
    final saved = await pushRoot<bool>(context, (_) => page);
    if (saved == true && mounted) {
      switch (_engine) {
        case 'pg':
          _pgKey.currentState?.reload();
        case 'redis':
          _redisKey.currentState?.reload();
        default:
          _mysqlKey.currentState?.reload();
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    final canAdd = isAdmin && _engine != 'sqlite';
    return Scaffold(
      appBar: AppBar(
        title: const Text('数据库'),
        actions: [
          IconButton(
            tooltip: '回收站',
            icon: const Icon(Icons.auto_delete_outlined),
            onPressed: () => context.push('/trash'),
          ),
          if (canAdd)
            IconButton(
              tooltip: _engine == 'redis' ? '添加实例' : '添加服务器',
              icon: const Icon(Icons.add),
              onPressed: _add,
            ),
          const SizedBox(width: 4),
        ],
      ),
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _engineSwitcher(),
          Expanded(child: _pane()),
        ],
      ),
    );
  }

  Widget _engineSwitcher() {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 10, 16, 4),
      child: Row(
        children: [
          for (final (i, e) in _engines.indexed) ...[
            if (i > 0) const SizedBox(width: 8),
            Expanded(child: _engineChip(e.id, e.label)),
          ],
        ],
      ),
    );
  }

  Widget _engineChip(String id, String label) {
    final selected = _engine == id;
    return InkWell(
      onTap: () => setState(() => _engine = id),
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: 8),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: selected ? context.panel.primary.withValues(alpha: 0.16) : Colors.transparent,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: selected ? context.panel.primary.withValues(alpha: 0.55) : context.panel.cardBorder,
          ),
        ),
        child: Text(
          label,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(
            fontSize: 12,
            height: 1.2,
            fontWeight: selected ? FontWeight.w600 : FontWeight.w400,
            color: selected ? context.panel.primary : context.panel.textMuted,
          ),
        ),
      ),
    );
  }

  Widget _pane() {
    switch (_engine) {
      case 'pg':
        return _PgServersPane(key: _pgKey);
      case 'redis':
        return RedisServersPane(key: _redisKey);
      case 'sqlite':
        return const SqliteServersPane();
      default:
        return MysqlServersPane(key: _mysqlKey);
    }
  }
}

/// PostgreSQL 服务器列表:GET /db/pg/servers(所有登录用户可读,密码不回传,本机记录排最前)。
/// 点击进入库管理页;admin 项内 编辑/测试连接/连接信息/修改管理密码/删除。
class _PgServersPane extends ConsumerStatefulWidget {
  const _PgServersPane({super.key});

  @override
  ConsumerState<_PgServersPane> createState() => _PgServersPaneState();
}

class _PgServersPaneState extends ConsumerState<_PgServersPane> {
  List<PgServer>? _servers;
  bool _loading = true;
  String? _error;
  int? _testingId; // 正在测试连接的服务器 ID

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
      final list = await ref.read(apiClientProvider).get<List<dynamic>>('/db/pg/servers');
      if (!mounted) return;
      setState(() {
        _servers = [
          for (final e in list) PgServer.fromMap((e as Map).cast<String, dynamic>()),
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

  /// 供外壳在新建/编辑返回后刷新列表。
  void reload() => _load();

  void _snack(String msg, {bool error = false}) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(msg, style: TextStyle(color: error ? context.panel.error : null)),
      ));
  }

  Future<void> _editServer(PgServer s) async {
    final saved =
        await pushRoot<bool>(context, (_) => PgServerFormPage(server: s));
    if (saved == true && mounted) _load();
  }

  /// 测试连接:POST /db/pg/servers/:id/test → {ok, message, version}。
  Future<void> _test(PgServer s) async {
    setState(() => _testingId = s.id);
    try {
      final res = PgTestResult.fromMap(
        await ref
            .read(apiClientProvider)
            .post<Map<String, dynamic>>('/db/pg/servers/${s.id}/test'),
      );
      if (!mounted) return;
      if (res.ok) {
        _snack(res.version.isEmpty ? '连接成功' : '连接成功(PostgreSQL ${res.version})');
      } else {
        _snack(res.message.isEmpty ? '连接失败' : res.message, error: true);
      }
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    } finally {
      if (mounted) setState(() => _testingId = null);
    }
  }

  /// 删除:DELETE /db/pg/servers/:id(仅删面板记录,不动真实服务器)。
  Future<void> _deleteServer(PgServer s) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '删除服务器「${s.name}」?\n仅删除面板记录,不影响真实服务器。',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete<dynamic>('/db/pg/servers/${s.id}');
      if (!mounted) return;
      _snack('已删除');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 连接信息:GET /db/pg/servers/:id/conn-info(admin,含明文密码),bottom sheet + 复制。
  Future<void> _showConnInfo(PgServer s) async {
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/db/pg/servers/${s.id}/conn-info');
      if (!mounted) return;
      final info = PgConnInfo.fromMap(d);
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
                _connRow('用户名', info.username, sheetContext),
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

  /// 修改管理密码:PUT /db/pg/servers/:id/password(admin)。
  Future<void> _changeAdminPassword(PgServer s) async {
    final passwordCtrl = TextEditingController();
    var ok = false;
    await FormSheet.show(
      context,
      title: '修改管理密码 · ${s.name}',
      submitLabel: '修改',
      children: [
        Text(
          '管理角色:${s.username}',
          style: monoStyle(fontSize: 12.5, color: context.panel.textMuted),
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: passwordCtrl,
          obscureText: true,
          style: const TextStyle(fontSize: 14),
          decoration: const InputDecoration(hintText: '新密码(不含引号、反斜杠)'),
          validator: pgPasswordValidator,
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).put<dynamic>(
          '/db/pg/servers/${s.id}/password',
          body: {'password': passwordCtrl.text},
        );
        ok = true;
      },
    );
    if (!ok || !mounted) return;
    _snack('密码已更新');
  }

  Future<void> _serverActions(PgServer s) async {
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
              title: const Text('修改管理密码', style: TextStyle(fontSize: 14)),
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
        await _changeAdminPassword(s);
      case 'delete':
        await _deleteServer(s);
    }
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    return _buildBody(isAdmin);
  }

  Widget _buildBody(bool isAdmin) {
    if (_loading && _servers == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final servers = _servers;
    if (_error != null && servers == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (servers == null || servers.isEmpty) {
      return EmptyState(
        text: isAdmin ? '暂无 PostgreSQL 服务器,点右上角 + 添加' : '暂无可访问的 PostgreSQL 服务器',
      );
    }
    return ListView.separated(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      itemCount: servers.length,
      separatorBuilder: (_, _) => const SizedBox(height: 12),
      itemBuilder: (context, i) => _card(servers[i], isAdmin),
    );
  }

  Widget _card(PgServer s, bool isAdmin) {
    return PanelCard(
      onTap: () {
        pushRoot<void>(context, (_) => PgDatabasesPage(server: s));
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
                const SizedBox(height: 8),
                Row(
                  children: [
                    Icon(Icons.person_outline, size: 14, color: context.panel.textMuted),
                    const SizedBox(width: 4),
                    Text(s.username,
                        style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
                    if (s.remark.isNotEmpty) ...[
                      const SizedBox(width: 12),
                      Expanded(
                        child: Text(
                          s.remark,
                          style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                    ],
                  ],
                ),
              ],
            ),
          ),
          if (isAdmin)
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
                    tooltip: '服务器操作',
                    icon: Icon(Icons.more_vert, size: 20, color: context.panel.textMuted),
                    onPressed: () => _serverActions(s),
                  ),
        ],
      ),
    );
  }

  /// kind 徽标:docker→Docker(主色)、remote→远程(灰)、local→本机(成功色新样式)。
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
