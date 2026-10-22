import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_row_editor_sheet.dart';
import 'db_table_models.dart';

/// 表详情(三引擎复用):顶部「数据 / 结构」二 tab。
/// 数据:排序 + pageSize=20 分页 + 紧凑行卡片(行操作:编辑/删除,需表有主键)+ 插入行;
/// 结构:列清单(名称/类型/PRI/nullable/默认/extra/注释)+ 索引清单。
class DbTableDetailPage extends ConsumerStatefulWidget {
  const DbTableDetailPage({
    super.key,
    required this.basePath,
    required this.engine,
    required this.table,
  });

  final String basePath;
  final DbEngine engine;
  final String table;

  @override
  ConsumerState<DbTableDetailPage> createState() => _DbTableDetailPageState();
}

class _DbTableDetailPageState extends ConsumerState<DbTableDetailPage> {
  static const _pageSize = 20;

  String get _tablePath =>
      '${widget.basePath}/tables/${Uri.encodeComponent(widget.table)}';

  int _tab = 0; // 0 数据 / 1 结构

  DbTableStructure? _structure;
  String? _structureError;

  DbRowsPage? _rows;
  String? _rowsError;
  bool _rowsLoading = true;
  int _page = 1;
  String? _sortCol; // null = 默认顺序
  bool _sortAsc = true;

  @override
  void initState() {
    super.initState();
    _loadStructure();
    _loadRows();
  }

  Future<void> _loadStructure() async {
    setState(() => _structureError = null);
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>(_tablePath);
      if (!mounted) return;
      setState(() => _structure = DbTableStructure.fromMap(d));
    } catch (e) {
      if (!mounted) return;
      setState(
        () => _structureError = e is ApiError ? e.message : e.toString(),
      );
    }
  }

  Future<void> _loadRows() async {
    setState(() {
      _rowsLoading = true;
      _rowsError = null;
    });
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>(
            '$_tablePath/rows',
            query: {
              'page': _page,
              'pageSize': _pageSize,
              if (_sortCol != null) 'sort': _sortCol,
              if (_sortCol != null) 'order': _sortAsc ? 'asc' : 'desc',
            },
          );
      if (!mounted) return;
      final p = DbRowsPage.fromMap(d);
      // 删末页最后一行等场景:_page 超出总页数 → 钳制后按正确页重查,消除「第 3 / 2 页」倒挂
      final totalPages = p.total <= 0
          ? 1
          : (p.total + p.pageSize - 1) ~/ p.pageSize;
      final clamped = _page.clamp(1, totalPages);
      if (clamped != _page) {
        setState(() => _page = clamped);
        return _loadRows();
      }
      setState(() {
        _rows = p;
        _rowsLoading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _rowsLoading = false;
        _rowsError = e is ApiError ? e.message : e.toString();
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

  /// 行数据 → 列名 → 原值映射(num 保持 num)。
  Map<String, Object?> _rowMap(List<Object?> row) {
    final cols = _rows?.columns ?? const <String>[];
    return {
      for (var i = 0; i < cols.length && i < row.length; i++) cols[i]: row[i],
    };
  }

  /// 插入行(FormSheet 动态表单),成功刷新当前页。
  Future<void> _insertRow() async {
    final structure = _structure;
    if (structure == null) return;
    final sql = await DbRowEditorSheet.show(
      context,
      basePath: widget.basePath,
      table: widget.table,
      structure: structure,
      mode: DbRowEditorMode.insert,
    );
    if (!mounted || sql == null) return;
    _snackWithSql('行已插入', sql);
    _loadRows();
  }

  /// 编辑行:定位 pk 取行原值;成功刷新当前页。
  Future<void> _editRow(List<Object?> row) async {
    final structure = _structure;
    if (structure == null) return;
    final sql = await DbRowEditorSheet.show(
      context,
      basePath: widget.basePath,
      table: widget.table,
      structure: structure,
      mode: DbRowEditorMode.edit,
      original: _rowMap(row),
    );
    if (!mounted || sql == null) return;
    _snackWithSql('行已更新', sql);
    _loadRows();
  }

  /// 删除行:DELETE $base/rows {table, pk};pk 键值取行原值。
  Future<void> _deleteRow(List<Object?> row) async {
    final structure = _structure;
    if (structure == null || !structure.hasPrimaryKey) return;
    final original = _rowMap(row);
    final pk = {for (final k in structure.primaryKey) k: original[k]};
    final ok = await ConfirmSheet.show(
      context,
      title:
          '删除该行?\nWHERE ${structure.primaryKey.join(', ')} = '
          '${pk.values.map((v) => v ?? 'NULL').join(', ')},删除后不可恢复。',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      final res = await ref
          .read(apiClientProvider)
          .delete<Map<String, dynamic>>(
            '${widget.basePath}/rows',
            body: {'table': widget.table, 'pk': pk},
          );
      if (!mounted) return;
      _snackWithSql('行已删除', res['sql'] as String? ?? '');
      _loadRows();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 行操作 sheet:编辑行 / 删除行。
  /// 结构未加载 → 「表结构未加载,请返回重进」;结构加载成功但无主键 → 「该表没有主键,无法定位行」。
  Future<void> _rowActions(List<Object?> row) async {
    final structure = _structure;
    final hasPk = structure?.hasPrimaryKey ?? false;
    await showModalBottomSheet<void>(
      context: context,
      builder: (_) => SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(8, 0, 8, 12),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (structure == null)
                Padding(
                  padding: EdgeInsets.symmetric(vertical: 16),
                  child: Text(
                    '表结构未加载,请返回重进',
                    style: TextStyle(fontSize: 13, color: context.panel.textMuted),
                  ),
                )
              else if (!hasPk)
                Padding(
                  padding: EdgeInsets.symmetric(vertical: 16),
                  child: Text(
                    '该表没有主键,无法定位行',
                    style: TextStyle(fontSize: 13, color: context.panel.textMuted),
                  ),
                ),
              ListTile(
                enabled: hasPk,
                leading: Icon(
                  Icons.edit_outlined,
                  color: hasPk ? context.panel.primary : context.panel.textMuted,
                ),
                title: Text(
                  '编辑行',
                  style: TextStyle(color: hasPk ? null : context.panel.textMuted),
                ),
                onTap: () {
                  Navigator.of(context).pop();
                  _editRow(row);
                },
              ),
              ListTile(
                enabled: hasPk,
                leading: Icon(
                  Icons.delete_outline,
                  color: hasPk ? context.panel.error : context.panel.textMuted,
                ),
                title: Text(
                  '删除行',
                  style: TextStyle(
                    color: hasPk ? context.panel.error : context.panel.textMuted,
                  ),
                ),
                onTap: () {
                  Navigator.of(context).pop();
                  _deleteRow(row);
                },
              ),
            ],
          ),
        ),
      ),
    );
  }

  /// 排序 sheet:选列 + asc/desc,应用后回到第 1 页重查。
  Future<void> _pickSort() async {
    final structure = _structure;
    if (structure == null || structure.columns.isEmpty) return;
    var col = _sortCol ?? structure.columns.first.name;
    var asc = _sortAsc;
    final applied = await showModalBottomSheet<bool>(
      context: context,
      builder: (_) => StatefulBuilder(
        builder: (context, setSheetState) => SafeArea(
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 0, 20, 16),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Padding(
                  padding: EdgeInsets.symmetric(vertical: 8),
                  child: Text(
                    '排序',
                    textAlign: TextAlign.center,
                    style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
                  ),
                ),
                const SizedBox(height: 4),
                Flexible(
                  child: RadioGroup<String>(
                    groupValue: col,
                    onChanged: (v) => setSheetState(() => col = v ?? col),
                    child: ListView(
                      shrinkWrap: true,
                      children: [
                        for (final c in structure.columns)
                          RadioListTile<String>(
                            value: c.name,
                            title: Text(c.name, style: monoStyle(color: context.panel.textPrimary, fontSize: 13)),
                            dense: true,
                          ),
                      ],
                    ),
                  ),
                ),
                const SizedBox(height: 8),
                Row(
                  children: [
                    Expanded(
                      child: _orderChip(
                        setSheetState,
                        '升序 asc',
                        true,
                        asc,
                        (v) => asc = v,
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: _orderChip(
                        setSheetState,
                        '降序 desc',
                        false,
                        asc,
                        (v) => asc = v,
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 16),
                FilledButton(
                  onPressed: () => Navigator.of(context).pop(true),
                  child: const Text('应用'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
    if (applied != true || !mounted) return;
    setState(() {
      _sortCol = col;
      _sortAsc = asc;
      _page = 1;
    });
    _loadRows();
  }

  Widget _orderChip(
    StateSetter setSheetState,
    String label,
    bool value,
    bool current,
    ValueChanged<bool> onPick,
  ) {
    final selected = value == current;
    return OutlinedButton(
      onPressed: () => setSheetState(() => onPick(value)),
      style: OutlinedButton.styleFrom(
        foregroundColor: selected ? context.panel.primary : context.panel.textMuted,
        side: BorderSide(
          color: selected ? context.panel.primary : context.panel.cardBorder,
        ),
        minimumSize: const Size.fromHeight(42),
      ),
      child: Text(label),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(widget.table, maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          IconButton(
            tooltip: '插入行',
            icon: const Icon(Icons.playlist_add),
            onPressed: _insertRow,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
            child: SegmentedButton<int>(
              segments: const [
                ButtonSegment(value: 0, label: Text('数据')),
                ButtonSegment(value: 1, label: Text('结构')),
              ],
              selected: {_tab},
              onSelectionChanged: (s) => setState(() => _tab = s.first),
              showSelectedIcon: false,
            ),
          ),
          Expanded(child: _tab == 0 ? _dataTab() : _structureTab()),
        ],
      ),
    );
  }

  // ---------- 数据 tab ----------

  Widget _dataTab() {
    if (_rowsLoading && _rows == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final rows = _rows;
    if (_rowsError != null && rows == null) {
      return ErrorRetry(message: _rowsError!, onRetry: _loadRows);
    }
    return RefreshIndicator(
      onRefresh: () async {
        if (_structureError != null) await _loadStructure();
        await _loadRows();
      },
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          _sortBar(),
          const SizedBox(height: 10),
          if (rows == null || rows.rows.isEmpty)
            const Padding(
              padding: EdgeInsets.only(top: 40),
              child: EmptyState(text: '暂无数据,点右上角「插入行」添加'),
            )
          else ...[
            for (final row in rows.rows) ...[
              _rowCard(row),
              const SizedBox(height: 8),
            ],
            const SizedBox(height: 4),
            _pager(rows),
          ],
        ],
      ),
    );
  }

  /// 排序控件:当前排序列+方向(未显式排序且有主键 → 主键 asc;无主键 → 「默认顺序」)。
  Widget _sortBar() {
    final structure = _structure;
    String label;
    if (_sortCol != null) {
      label = '$_sortCol · ${_sortAsc ? '升序' : '降序'}';
    } else if (structure != null && structure.hasPrimaryKey) {
      label = '${structure.primaryKey.join(', ')} · 升序(默认)';
    } else {
      label = '默认顺序';
    }
    return PanelCard(
      onTap: _pickSort,
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      child: Row(
        children: [
          Icon(Icons.sort, size: 16, color: context.panel.primary),
          const SizedBox(width: 8),
          Text(label, style: monoStyle(color: context.panel.textPrimary, fontSize: 12.5)),
          const Spacer(),
          Icon(
            Icons.keyboard_arrow_down,
            size: 18,
            color: context.panel.textMuted,
          ),
        ],
      ),
    );
  }

  /// 紧凑行卡片:每列「列名: 值」一行;null → NULL 灰斜体;主键列名带 PRI 徽标。
  Widget _rowCard(List<Object?> row) {
    final structure = _structure;
    final cols = _rows?.columns ?? const <String>[];
    final pkSet = structure?.primaryKey.toSet() ?? const <String>{};
    return PanelCard(
      onTap: () => _rowActions(row),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          for (var i = 0; i < cols.length; i++)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 2),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    cols[i],
                    style: monoStyle(fontSize: 12, color: context.panel.textMuted),
                  ),
                  if (pkSet.contains(cols[i])) ...[
                    const SizedBox(width: 4),
                    const _Badge(label: 'PRI'),
                  ],
                  const SizedBox(width: 6),
                  Text(
                    ':',
                    style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                  ),
                  const SizedBox(width: 6),
                  Expanded(
                    child: row[i] == null
                        ? Text(
                            'NULL',
                            style: TextStyle(
                              fontSize: 12,
                              fontStyle: FontStyle.italic,
                              color: context.panel.textMuted,
                            ),
                          )
                        : Text(
                            '${row[i]}',
                            style: monoStyle(color: context.panel.textPrimary, fontSize: 12.5),
                            maxLines: 3,
                            overflow: TextOverflow.ellipsis,
                          ),
                  ),
                ],
              ),
            ),
        ],
      ),
    );
  }

  /// 分页条:上一页 / 第 x / y 页 · 共 n 行 / 下一页。
  Widget _pager(DbRowsPage rows) {
    return Row(
      children: [
        OutlinedButton(
          onPressed: rows.page > 1
              ? () {
                  setState(() => _page = rows.page - 1);
                  _loadRows();
                }
              : null,
          style: OutlinedButton.styleFrom(minimumSize: const Size(0, 40)),
          child: const Text('上一页'),
        ),
        Expanded(
          child: Text(
            '第 ${rows.page} / ${rows.totalPages} 页 · 共 ${rows.total} 行',
            textAlign: TextAlign.center,
            style: monoStyle(fontSize: 12, color: context.panel.textMuted),
          ),
        ),
        OutlinedButton(
          onPressed: rows.page < rows.totalPages
              ? () {
                  setState(() => _page = rows.page + 1);
                  _loadRows();
                }
              : null,
          style: OutlinedButton.styleFrom(minimumSize: const Size(0, 40)),
          child: const Text('下一页'),
        ),
      ],
    );
  }

  // ---------- 结构 tab ----------

  Widget _structureTab() {
    final structure = _structure;
    if (structure == null && _structureError == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (structure == null) {
      return ErrorRetry(
        message: _structureError ?? '加载失败',
        onRetry: _loadStructure,
      );
    }
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
      children: [
        PanelCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const SectionTitle(icon: Icons.view_column_outlined, title: '字段'),
              const SizedBox(height: 8),
              for (final c in structure.columns) _columnEntry(c),
            ],
          ),
        ),
        const SizedBox(height: 12),
        PanelCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const SectionTitle(icon: Icons.bolt_outlined, title: '索引'),
              const SizedBox(height: 8),
              if (structure.indexes.isEmpty)
                Text(
                  '暂无索引',
                  style: TextStyle(fontSize: 13, color: context.panel.textMuted),
                )
              else
                for (final idx in structure.indexes) _indexEntry(idx),
            ],
          ),
        ),
      ],
    );
  }

  Widget _columnEntry(DbTableColumn c) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Flexible(
                child: Text(
                  c.name,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13, weight: FontWeight.w600),
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              const SizedBox(width: 8),
              Flexible(
                child: Text(
                  c.type,
                  style: monoStyle(fontSize: 12, color: context.panel.textMuted),
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              const Spacer(),
              if (c.isPrimaryKey) ...[
                const _Badge(label: 'PRI'),
                const SizedBox(width: 6),
              ],
              if (c.nullable) const _Badge(label: '可空', muted: true),
            ],
          ),
          if (c.defaultValue != null ||
              c.extra.isNotEmpty ||
              c.comment.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 2, left: 2),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  if (c.defaultValue != null)
                    Text(
                      '默认 ${c.defaultValue}',
                      style: monoStyle(
                        fontSize: 11,
                        color: context.panel.textMuted,
                      ),
                    ),
                  if (c.extra.isNotEmpty)
                    Text(
                      c.extra,
                      style: TextStyle(
                        fontSize: 11,
                        color: context.panel.textMuted,
                      ),
                    ),
                  if (c.comment.isNotEmpty)
                    Text(
                      c.comment,
                      style: TextStyle(
                        fontSize: 11,
                        color: context.panel.textMuted,
                      ),
                    ),
                ],
              ),
            ),
        ],
      ),
    );
  }

  Widget _indexEntry(DbTableIndex idx) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Flexible(
                child: Text(
                  idx.name,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              const SizedBox(width: 8),
              _Badge(
                label: idx.unique ? 'UNIQUE' : 'INDEX',
                muted: !idx.unique,
              ),
            ],
          ),
          const SizedBox(height: 2),
          Text(
            idx.display,
            style: monoStyle(fontSize: 11, color: context.panel.textMuted),
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
          ),
        ],
      ),
    );
  }
}

/// 小徽标(PRI / 可空 / UNIQUE / INDEX)。
class _Badge extends StatelessWidget {
  const _Badge({required this.label, this.muted = false});

  final String label;
  final bool muted;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
      decoration: BoxDecoration(
        color: muted
            ? context.panel.cardBorder
            : context.panel.primary.withValues(alpha: 0.18),
        borderRadius: BorderRadius.circular(5),
      ),
      child: Text(
        label,
        style: TextStyle(
          fontSize: 9.5,
          height: 1.5,
          fontWeight: FontWeight.w700,
          color: muted ? context.panel.textMuted : context.panel.primary,
        ),
      ),
    );
  }
}
