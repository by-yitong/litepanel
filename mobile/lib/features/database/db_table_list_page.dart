import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_create_table_page.dart';
import 'db_table_detail_page.dart';
import 'db_table_models.dart';

/// 表清单页(三引擎复用):GET $base/tables。表行 tap → 表详情;
/// 行内「更多」:清空表(ConfirmSheet)/ 删除表(输表名确认);右上「+ 新建表」(全体用户)。
class DbTableListPage extends ConsumerStatefulWidget {
  const DbTableListPage({
    super.key,
    required this.basePath,
    required this.engine,
    required this.title,
  });

  final String basePath;
  final DbEngine engine;
  final String title;

  @override
  ConsumerState<DbTableListPage> createState() => _DbTableListPageState();
}

class _DbTableListPageState extends ConsumerState<DbTableListPage> {
  List<DbTableInfo>? _tables;
  bool _loading = true;
  String? _error;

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
      final list = await ref
          .read(apiClientProvider)
          .get<List<dynamic>>('${widget.basePath}/tables');
      if (!mounted) return;
      setState(() {
        _tables = [
          for (final e in list)
            DbTableInfo.fromMap((e as Map).cast<String, dynamic>()),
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

  /// 新建表:成功 pop 回本页并携带 sql,刷新清单。
  Future<void> _createTable() async {
    final sql = await pushRoot<String>(
      context,
      (_) => DbCreateTablePage(basePath: widget.basePath, engine: widget.engine),
    );
    if (!mounted) return;
    if (sql == null) return;
    _snackWithSql('表已创建', sql);
    _load();
  }

  /// 清空表:POST $base/tables/:table/truncate,成功 SnackBar 用响应 message。
  Future<void> _truncateTable(DbTableInfo t) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '清空表「${t.name}」?\n将删除表内全部行,数据不可恢复。',
      danger: true,
      confirmLabel: '清空',
    );
    if (!ok || !mounted) return;
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>(
            '${widget.basePath}/tables/${Uri.encodeComponent(t.name)}/truncate',
          );
      if (!mounted) return;
      _snackWithSql(
        res['message'] as String? ?? '已清空',
        res['sql'] as String? ?? '',
      );
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 删除表:DELETE $base/tables/:table(DROP TABLE);输表名确认,同删库交互。
  Future<void> _deleteTable(DbTableInfo t) async {
    final nameCtrl = TextEditingController();
    var ok = false;
    String sql = '';
    try {
      await FormSheet.show(
        context,
        title: '删除表「${t.name}」',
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
            decoration: InputDecoration(hintText: '输入「${t.name}」确认'),
            validator: (v) => (v == t.name) ? null : '输入与表名不一致',
          ),
        ],
        onSubmit: () async {
          final res = await ref
              .read(apiClientProvider)
              .delete<Map<String, dynamic>>(
                '${widget.basePath}/tables/${Uri.encodeComponent(t.name)}',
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
    _load();
  }

  /// 行内操作 sheet:清空表 / 删除表。
  Future<void> _tableActions(DbTableInfo t) async {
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
                  _truncateTable(t);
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
                  _deleteTable(t);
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
        title: Text(widget.title, maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          IconButton(
            tooltip: '新建表',
            icon: const Icon(Icons.add),
            onPressed: _createTable,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _tables == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final tables = _tables;
    if (_error != null && tables == null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
        children: [
          if (tables == null || tables.isEmpty)
            const Padding(
              padding: EdgeInsets.only(top: 60),
              child: EmptyState(text: '暂无数据表,点右上角 + 新建'),
            )
          else
            for (final t in tables) ...[
              _tableCard(t),
              const SizedBox(height: 10),
            ],
        ],
      ),
    );
  }

  Widget _tableCard(DbTableInfo t) {
    return PanelCard(
      onTap: () {
        pushRoot<void>(
          context,
          (_) => DbTableDetailPage(
            basePath: widget.basePath,
            engine: widget.engine,
            table: t.name,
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
                  t.name,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 14, weight: FontWeight.w600),
                ),
                const SizedBox(height: 4),
                Row(
                  children: [
                    Text(
                      t.rowsLabel,
                      style: monoStyle(
                        fontSize: 12,
                        color: context.panel.textMuted,
                      ),
                    ),
                    const SizedBox(width: 10),
                    Text(
                      t.sizeLabel,
                      style: monoStyle(
                        fontSize: 12,
                        color: context.panel.textMuted,
                      ),
                    ),
                  ],
                ),
                if (t.comment.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Text(
                    t.comment,
                    style: TextStyle(
                      fontSize: 12,
                      color: context.panel.textMuted,
                    ),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                ],
              ],
            ),
          ),
          IconButton(
            tooltip: '表操作',
            icon: Icon(
              Icons.more_vert,
              size: 20,
              color: context.panel.textMuted,
            ),
            onPressed: () => _tableActions(t),
          ),
        ],
      ),
    );
  }
}
