import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_create_table_page.dart';
import 'db_sqlite_models.dart';
import 'db_table_detail_page.dart';
import 'db_table_models.dart';

/// SQLite 文件库详情:表清单卡(表名 + 列数,tap 进表详情,行尾菜单 清空/删除表)。
/// 查询走表数据浏览页(表详情);AppBar 动作:新建表、VACUUM 压缩、删除文件库(删除成功 pop 回列表)。
class SqliteDetailPage extends ConsumerStatefulWidget {
  const SqliteDetailPage({super.key, required this.file});

  final SqliteFile file;

  @override
  ConsumerState<SqliteDetailPage> createState() => _SqliteDetailPageState();
}

class _SqliteDetailPageState extends ConsumerState<SqliteDetailPage> {
  SqliteFile get _file => widget.file;

  List<SqliteTable>? _tables;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _loadTables();
  }

  Future<void> _loadTables() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final list = await ref
          .read(apiClientProvider)
          .get<List<dynamic>>('/db/sqlite/files/${_file.id}/tables');
      if (!mounted) return;
      setState(() {
        _tables = [
          for (final e in list)
            SqliteTable.fromMap((e as Map).cast<String, dynamic>()),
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

  /// VACUUM:POST /db/sqlite/files/:id/vacuum(回收已删除页面空间)。
  Future<void> _vacuum() async {
    final ok = await ConfirmSheet.show(
      context,
      title: '对「${_file.name}」执行 VACUUM?\n回收已删除页面占用的磁盘空间。',
      confirmLabel: '执行',
    );
    if (!ok || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .post<dynamic>('/db/sqlite/files/${_file.id}/vacuum');
      if (!mounted) return;
      _snack('VACUUM 完成');
      _loadTables();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 删除文件库:默认移入回收站(DELETE /db/sqlite/files/:id,可在回收站恢复);
  /// 「永久删除」再作危险确认,DELETE ...?permanent=1(记录 + 磁盘 .db/wal/shm,不可恢复)。
  /// 成功后 pop 回列表(列表在返回后自动刷新)。
  Future<void> _deleteFile() async {
    final choice = await RecycleDeleteSheet.show(
      context,
      title: '删除文件库「${_file.name}」',
      message: '删除后可在回收站恢复;永久删除不可恢复。',
    );
    if (choice == null || !mounted) return;
    final permanent = choice == RecycleDeleteChoice.permanent;
    if (permanent) {
      final ok = await ConfirmSheet.show(
        context,
        title: '永久删除文件库「${_file.name}」?\n将删除记录与磁盘上的 .db 文件(含 wal/shm),数据不可恢复。',
        danger: true,
        confirmLabel: '永久删除',
      );
      if (!ok || !mounted) return;
    }
    try {
      await ref.read(apiClientProvider).delete<dynamic>(
            '/db/sqlite/files/${_file.id}',
            query: permanent ? {'permanent': '1'} : null,
          );
      if (!mounted) return;
      _snack(permanent ? '文件库已永久删除' : '已移入回收站,可在回收站恢复');
      Navigator.of(context).pop();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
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

  /// 写操作成功 SnackBar,附「复制 SQL」action(sql 为响应语句原文)。
  void _snackWithSql(String msg, String sql) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(msg),
          action: SnackBarAction(
            label: '复制 SQL',
            onPressed: () => Clipboard.setData(ClipboardData(text: sql)),
          ),
        ),
      );
  }

  /// 新建表:POST /db/sqlite/files/:id/tables;成功返回后刷新表清单。
  Future<void> _createTable() async {
    final sql = await pushRoot<String>(
      context,
      (_) => DbCreateTablePage(
        basePath: '/db/sqlite/files/${_file.id}',
        engine: DbEngine.sqlite,
      ),
    );
    if (!mounted || sql == null) return;
    _snackWithSql('表已创建', sql);
    _loadTables();
  }

  /// 清空表:POST /db/sqlite/files/:id/tables/:table/truncate,SnackBar 用响应 message。
  Future<void> _truncateTable(String name) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '清空表「$name」?\n将删除表内全部行,数据不可恢复。',
      danger: true,
      confirmLabel: '清空',
    );
    if (!ok || !mounted) return;
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>(
            '/db/sqlite/files/${_file.id}/tables/${Uri.encodeComponent(name)}/truncate',
          );
      if (!mounted) return;
      _snackWithSql(
        res['message'] as String? ?? '已清空',
        res['sql'] as String? ?? '',
      );
      _loadTables();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 删除表:DELETE /db/sqlite/files/:id/tables/:table(DROP TABLE);输表名确认。
  Future<void> _deleteTable(String name) async {
    final nameCtrl = TextEditingController();
    var ok = false;
    String sql = '';
    try {
      await FormSheet.show(
        context,
        title: '删除表「$name」',
        submitLabel: '确认删除',
        children: [
          Text(
            '将执行 DROP TABLE,数据不可恢复;请输入完整表名以确认。',
            style: TextStyle(fontSize: 13, color: context.panel.error),
          ),
          const SizedBox(height: 12),
          TextFormField(
            controller: nameCtrl,
            style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
            decoration: InputDecoration(hintText: '输入「$name」确认'),
            validator: (v) => (v == name) ? null : '输入与表名不一致',
          ),
        ],
        onSubmit: () async {
          final res = await ref
              .read(apiClientProvider)
              .delete<Map<String, dynamic>>(
                '/db/sqlite/files/${_file.id}/tables/${Uri.encodeComponent(name)}',
              );
          sql = res['sql'] as String? ?? '';
          ok = true;
        },
      );
    } finally {
      nameCtrl.dispose();
    }
    if (!ok || !mounted) return;
    _snackWithSql('表已删除', sql);
    _loadTables();
  }

  /// 表行行尾菜单:清空表 / 删除表(交互同表清单页)。
  Future<void> _tableActions(String name) async {
    await showModalBottomSheet<void>(
      context: context,
      builder: (_) => SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(8, 0, 8, 12),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              ListTile(
                leading: Icon(
                  Icons.delete_sweep_outlined,
                  color: context.panel.primary,
                ),
                title: const Text('清空表'),
                onTap: () {
                  Navigator.of(context).pop();
                  _truncateTable(name);
                },
              ),
              ListTile(
                leading: Icon(
                  Icons.delete_outline,
                  color: context.panel.error,
                ),
                title: Text(
                  '删除表',
                  style: TextStyle(color: context.panel.error),
                ),
                onTap: () {
                  Navigator.of(context).pop();
                  _deleteTable(name);
                },
              ),
            ],
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(_file.name, maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          IconButton(
            tooltip: '新建表',
            icon: const Icon(Icons.add),
            onPressed: _createTable,
          ),
          IconButton(
            tooltip: 'VACUUM 压缩',
            icon: const Icon(Icons.cleaning_services_outlined),
            onPressed: _vacuum,
          ),
          IconButton(
            tooltip: '删除文件库',
            icon: Icon(Icons.delete_outline, color: context.panel.error),
            onPressed: _deleteFile,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _tablesArea(),
    );
  }

  Widget _tablesArea() {
    if (_loading && _tables == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null && _tables == null) {
      return ErrorRetry(message: _error!, onRetry: _loadTables);
    }
    final tables = _tables ?? const [];
    return RefreshIndicator(
      onRefresh: _loadTables,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 8),
        children: [
          PanelCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const SectionTitle(
                  icon: Icons.table_chart_outlined,
                  title: '表清单',
                ),
                const SizedBox(height: 8),
                if (tables.isEmpty)
                  Padding(
                    padding: EdgeInsets.only(top: 4),
                    child: Text(
                      '暂无数据表',
                      style: TextStyle(
                        fontSize: 13,
                        color: context.panel.textMuted,
                      ),
                    ),
                  )
                else
                  for (final t in tables) _tableRow(t),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _tableRow(SqliteTable t) {
    // 表行 tap → 表详情(数据/结构/行编辑,database-sqlite.md §7)
    return InkWell(
      onTap: () {
        pushRoot<void>(
          context,
          (_) => DbTableDetailPage(
            basePath: '/db/sqlite/files/${_file.id}',
            engine: DbEngine.sqlite,
            table: t.name,
          ),
        );
      },
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 5),
        child: Row(
          children: [
            Expanded(
              child: Text(
                t.name,
                style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
            ),
            const SizedBox(width: 8),
            Text(
              '${t.columns} 列',
              style: TextStyle(fontSize: 12, color: context.panel.textMuted),
            ),
            Icon(
              Icons.chevron_right,
              size: 18,
              color: context.panel.textMuted,
            ),
            IconButton(
              tooltip: '表操作',
              icon: Icon(
                Icons.more_vert,
                size: 20,
                color: context.panel.textMuted,
              ),
              onPressed: () => _tableActions(t.name),
            ),
          ],
        ),
      ),
    );
  }
}
