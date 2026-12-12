import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_models.dart';
import 'db_table_list_page.dart';
import 'db_table_models.dart';
import 'db_version_chip.dart';

/// 库管理页(标题 = 服务器名):GET /db/servers/:id/databases。
/// 「+ 建库」(全体用户,普通用户由服务端加前缀);
/// 每库凭据展示/复制、删库(连专属账号一并删除)、账号改密(有专属账号时);
/// admin 另有右上角版本 chip(状态点+版本,点击弹运行状态/版本/地址/用户名 + 测试连接)。
class ServerDatabasesPage extends ConsumerStatefulWidget {
  const ServerDatabasesPage({super.key, required this.server});

  final DbServer server;

  @override
  ConsumerState<ServerDatabasesPage> createState() =>
      _ServerDatabasesPageState();
}

class _ServerDatabasesPageState extends ConsumerState<ServerDatabasesPage> {
  List<DbDatabase>? _dbs;
  bool _loading = true;
  String? _error;
  DbProbeResult _probe = const DbProbeResult(DbProbeStatus.loading);

  DbServer get _server => widget.server;

  @override
  void initState() {
    super.initState();
    _load();
    // test 接口仅 admin,非 admin 不发起探测
    if (ref.read(isAdminProvider)) _probeVersion();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final list = await ref
          .read(apiClientProvider)
          .get<List<dynamic>>('/db/servers/${_server.id}/databases');
      if (!mounted) return;
      setState(() {
        _dbs = [
          for (final e in list)
            DbDatabase.fromMap((e as Map).cast<String, dynamic>()),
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
      ..showSnackBar(
        SnackBar(
          content: Text(
            msg,
            style: TextStyle(color: error ? context.panel.error : null),
          ),
        ),
      );
  }

  void _copy(String label, String value) {
    Clipboard.setData(ClipboardData(text: value));
    _snack('已复制$label');
  }

  /// 建库:POST /db/servers/:id/databases {name, charset, password?}。
  /// v0.8 起自动创建同名专属账号;普通用户实际库名由服务端加「<用户名>_」前缀。
  Future<void> _createDb() async {
    final nameCtrl = TextEditingController();
    final charsetCtrl = TextEditingController(text: 'utf8mb4');
    final passwordCtrl = TextEditingController();
    String? actualName;
    await FormSheet.show(
      context,
      title: '新建数据库',
      submitLabel: '创建',
      children: [
        TextFormField(
          controller: nameCtrl,
          style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
          decoration: const InputDecoration(hintText: '数据库名'),
          validator: (v) {
            final s = v?.trim() ?? '';
            if (s.isEmpty) return '请输入数据库名';
            if (!RegExp(r'^[A-Za-z0-9_]+$').hasMatch(s)) return '仅允许字母、数字、下划线';
            return null;
          },
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: charsetCtrl,
          style: monoStyle(fontSize: 13.5, color: context.panel.textPrimary),
          decoration: const InputDecoration(hintText: '字符集(默认 utf8mb4)'),
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: passwordCtrl,
          obscureText: true,
          style: const TextStyle(fontSize: 14),
          decoration: const InputDecoration(hintText: '专属账号密码(留空随机生成)'),
          validator: (v) =>
              (v == null || v.isEmpty) ? null : dbPasswordValidator(v),
        ),
        const SizedBox(height: 8),
        Text(
          '建库自动创建同名专属账号;普通用户创建时,服务端自动为实际库名加「<用户名>_」前缀',
          style: TextStyle(fontSize: 12, color: context.panel.textMuted),
        ),
      ],
      onSubmit: () async {
        final body = <String, dynamic>{
          'name': nameCtrl.text.trim(),
          'charset': charsetCtrl.text.trim().isEmpty
              ? 'utf8mb4'
              : charsetCtrl.text.trim(),
        };
        final pw = passwordCtrl.text;
        if (pw.isNotEmpty) body['password'] = pw;
        final res = await ref
            .read(apiClientProvider)
            .post<Map<String, dynamic>>(
              '/db/servers/${_server.id}/databases',
              body: body,
            );
        actualName = res['name'] as String? ?? nameCtrl.text.trim();
      },
    );
    if (actualName == null || !mounted) return;
    _snack('数据库已创建:$actualName'); // 展示实际库名(含服务端加的前缀)
    _load();
  }

  /// 删库:默认移入回收站(DELETE /db/servers/:id/databases/:name,可在回收站恢复);
  /// 「永久删除」保留输库名确认,DELETE ...?permanent=1(连专属账号一并删除,不可恢复)。
  Future<void> _deleteDb(DbDatabase db) async {
    final choice = await RecycleDeleteSheet.show(
      context,
      title: '删除数据库「${db.name}」',
      message: '删除后可在回收站恢复;永久删除不可恢复。',
    );
    if (choice == null || !mounted) return;
    if (choice == RecycleDeleteChoice.recycle) {
      try {
        await ref.read(apiClientProvider).delete<dynamic>(
              '/db/servers/${_server.id}/databases/${Uri.encodeComponent(db.name)}',
            );
        if (!mounted) return;
        _snack('已移入回收站,可在回收站恢复');
        _load();
      } catch (e) {
        if (!mounted) return;
        _snack(e is ApiError ? e.message : e.toString(), error: true);
      }
      return;
    }
    final nameCtrl = TextEditingController();
    var ok = false;
    try {
      await FormSheet.show(
        context,
        title: '永久删除数据库「${db.name}」',
        submitLabel: '永久删除',
        children: [
          Text(
            db.hasAccount
                ? '将执行 DROP DATABASE ${db.name}(专属账号一并删除),数据不可恢复;请输入完整库名以确认。'
                : '将执行 DROP DATABASE ${db.name},数据不可恢复;请输入完整库名以确认。',
            style: TextStyle(fontSize: 13, color: context.panel.error),
          ),
          const SizedBox(height: 12),
          TextFormField(
            controller: nameCtrl,
            style: monoStyle(fontSize: 13.5, color: context.panel.textPrimary),
            decoration: InputDecoration(hintText: '输入「${db.name}」确认'),
            validator: (v) => (v == db.name) ? null : '输入与库名不一致',
          ),
        ],
        onSubmit: () async {
          await ref
              .read(apiClientProvider)
              .delete<dynamic>(
                '/db/servers/${_server.id}/databases/${Uri.encodeComponent(db.name)}',
                query: {'permanent': '1'},
              );
          ok = true;
        },
      );
    } finally {
      nameCtrl.dispose();
    }
    if (!ok || !mounted) return;
    _snack('数据库已永久删除');
    _load();
  }

  /// 库账号改密:PUT /db/servers/:id/databases/:name/password(归属人/admin)。
  Future<void> _changeDbPassword(DbDatabase db) async {
    final passwordCtrl = TextEditingController();
    var ok = false;
    await FormSheet.show(
      context,
      title: '修改账号密码 · ${db.name}',
      submitLabel: '修改',
      children: [
        Text(
          '该库专属账号:${db.username}',
          style: monoStyle(fontSize: 12.5, color: context.panel.textMuted),
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: passwordCtrl,
          obscureText: true,
          style: const TextStyle(fontSize: 14),
          decoration: const InputDecoration(hintText: '新密码(不含引号、反斜杠)'),
          validator: dbPasswordValidator,
        ),
      ],
      onSubmit: () async {
        await ref
            .read(apiClientProvider)
            .put<dynamic>(
              '/db/servers/${_server.id}/databases/${Uri.encodeComponent(db.name)}/password',
              body: {'password': passwordCtrl.text},
            );
        ok = true;
      },
    );
    if (!ok || !mounted) return;
    _snack('密码已更新');
    _load();
  }

  /// 版本探测(chip 数据源):POST /db/servers/:id/test(admin)→ {ok, version}。
  /// 失败静默置红点,点击 chip 弹层可重测。
  Future<DbProbeResult> _probeVersion() async {
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/db/servers/${_server.id}/test');
      final r = DbProbeResult(
        res['ok'] == true ? DbProbeStatus.ok : DbProbeStatus.failed,
        version: res['version'] as String? ?? '',
      );
      if (mounted) setState(() => _probe = r);
      return r;
    } catch (_) {
      const r = DbProbeResult(DbProbeStatus.failed);
      if (mounted) setState(() => _probe = r);
      return r;
    }
  }

  @override
  Widget build(BuildContext context) {
    final isAdmin = ref.watch(isAdminProvider);
    return Scaffold(
      appBar: AppBar(
        title: Text(_server.name, maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          if (isAdmin) ...[
            DbVersionChip(
              engineLabel: 'MySQL',
              status: _probe.status,
              version: _probe.version,
              onTap: () => showDbServerInfoSheet(
                context: context,
                engineLabel: 'MySQL',
                serverName: _server.name,
                address: _server.subtitle,
                username: _server.username,
                initial: _probe,
                onTest: _probeVersion,
              ),
            ),
            const SizedBox(width: 4),
          ],
          IconButton(
            tooltip: '新建数据库',
            icon: const Icon(Icons.add),
            onPressed: _createDb,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _dbs == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final dbs = _dbs;
    if (_error != null && dbs == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
      children: [
        if (dbs == null || dbs.isEmpty)
          const Padding(
            padding: EdgeInsets.only(top: 60),
            child: EmptyState(text: '暂无数据库,点右上角 + 新建'),
          )
        else
          for (final db in dbs) ...[_dbCard(db), const SizedBox(height: 10)],
      ],
    );
  }

  Widget _dbCard(DbDatabase db) {
    return PanelCard(
      // 库卡片 tap → 表清单(表级管理,docs/api/database.md 第 21 节)
      onTap: () {
        pushRoot<void>(
          context,
          (_) => DbTableListPage(
            basePath:
                '/db/servers/${_server.id}/databases/${Uri.encodeComponent(db.name)}',
            engine: DbEngine.mysql,
            title: db.name,
          ),
        );
      },
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  db.name,
                  style: monoStyle(
                      fontSize: 14,
                      weight: FontWeight.w600,
                      color: context.panel.textPrimary),
                ),
                const SizedBox(height: 4),
                Row(
                  children: [
                    Text(
                      _size(db.sizeMB),
                      style: monoStyle(
                        fontSize: 12,
                        color: context.panel.textMuted,
                      ),
                    ),
                    const SizedBox(width: 10),
                    Text(
                      db.charset,
                      style: TextStyle(
                        fontSize: 12,
                        color: context.panel.textMuted,
                      ),
                    ),
                  ],
                ),
                if (db.hasAccount) ...[
                  const SizedBox(height: 6),
                  _credentialRow(
                    icon: Icons.person_outline,
                    value: db.username,
                    label: '账号',
                  ),
                  const SizedBox(height: 2),
                  _credentialRow(
                    icon: Icons.key_outlined,
                    value: db.password,
                    label: '密码',
                  ),
                ],
              ],
            ),
          ),
          if (db.hasAccount)
            IconButton(
              tooltip: '修改账号密码',
              icon: Icon(
                Icons.password_outlined,
                size: 20,
                color: context.panel.textMuted,
              ),
              onPressed: () => _changeDbPassword(db),
            ),
          IconButton(
            tooltip: '删除数据库',
            icon: Icon(
              Icons.delete_outline,
              size: 20,
              color: context.panel.textMuted,
            ),
            onPressed: () => _deleteDb(db),
          ),
        ],
      ),
    );
  }

  Widget _credentialRow({
    required IconData icon,
    required String value,
    required String label,
  }) {
    return Row(
      children: [
        Icon(icon, size: 13, color: context.panel.textMuted),
        const SizedBox(width: 4),
        Expanded(
          child: Text(
            value,
            style: monoStyle(fontSize: 12, color: context.panel.textMuted),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ),
        SizedBox(
          width: 28,
          height: 24,
          child: IconButton(
            tooltip: '复制$label',
            icon: Icon(
              Icons.copy_outlined,
              size: 14,
              color: context.panel.textMuted,
            ),
            padding: EdgeInsets.zero,
            visualDensity: VisualDensity.compact,
            onPressed: () => _copy(label, value),
          ),
        ),
      ],
    );
  }

  static String _size(double mb) {
    if (mb >= 1024) return '${(mb / 1024).toStringAsFixed(2)} GB';
    if (mb <= 0) return '0 MB';
    return '${mb.toStringAsFixed(1)} MB';
  }
}
