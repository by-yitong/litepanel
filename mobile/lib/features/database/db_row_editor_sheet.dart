import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_table_models.dart';

enum DbRowEditorMode { insert, edit }

/// 行编辑/插入表单,按表结构动态生成:每列一个 NULL 开关(开=该列传 null,输入禁用)+
/// 文本输入;PK 列编辑时禁用(定位键),插入时留空=不传该列(自增留空即可)。
/// 提交成功经 [DbRowEditorSheet.show] 返回响应 sql(供 SnackBar 复制)。
class DbRowEditorSheet extends ConsumerStatefulWidget {
  const DbRowEditorSheet({
    super.key,
    required this.basePath,
    required this.table,
    required this.structure,
    required this.mode,
    this.original,
    required this.onDone,
  });

  final String basePath;
  final String table;
  final DbTableStructure structure;
  final DbRowEditorMode mode;

  /// 编辑模式原值(列名 → 行数据原值,num 保持 num)。
  final Map<String, Object?>? original;

  /// 提交成功回调(携带响应 sql)。
  final ValueChanged<String> onDone;

  /// 弹出并返回成功后的 sql(取消返回 null)。
  static Future<String?> show(
    BuildContext context, {
    required String basePath,
    required String table,
    required DbTableStructure structure,
    required DbRowEditorMode mode,
    Map<String, Object?>? original,
  }) async {
    String? sql;
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (_) => DbRowEditorSheet(
        basePath: basePath,
        table: table,
        structure: structure,
        mode: mode,
        original: original,
        onDone: (s) => sql = s,
      ),
    );
    return sql;
  }

  @override
  ConsumerState<DbRowEditorSheet> createState() => _DbRowEditorSheetState();
}

/// 表单内校验失败(FormSheet 错误区直出 message)。
class _SheetError implements Exception {
  const _SheetError(this.message);

  final String message;

  @override
  String toString() => message;
}

class _DbRowEditorSheetState extends ConsumerState<DbRowEditorSheet> {
  late final List<TextEditingController> _ctls;
  late final List<bool> _nulls; // true = 该列传 null

  DbTableStructure get _structure => widget.structure;
  bool get _isEdit => widget.mode == DbRowEditorMode.edit;

  @override
  void initState() {
    super.initState();
    final original = widget.original ?? const {};
    _ctls = [
      for (final c in _structure.columns)
        TextEditingController(text: _initialText(original[c.name])),
    ];
    _nulls = [
      for (final c in _structure.columns) _isEdit && original[c.name] == null,
    ];
  }

  @override
  void dispose() {
    for (final c in _ctls) {
      c.dispose();
    }
    super.dispose();
  }

  /// 原值 → 输入框文本(bool → true/false;null → 空串)。
  static String _initialText(Object? v) {
    if (v == null) return '';
    return v.toString();
  }

  /// 编辑提交只传值有变化的列(pk 不传);插入传全部非 pk-留空的列(空串也传)。
  Future<void> _submit() async {
    final api = ref.read(apiClientProvider);
    if (_isEdit) {
      final values = <String, Object?>{};
      for (var i = 0; i < _structure.columns.length; i++) {
        final col = _structure.columns[i];
        if (col.isPrimaryKey) continue; // 定位键不可改
        final original = widget.original?[col.name];
        // 原值为 string:文本精确比较,提交保持 string(不做类型嗅探,避免 '123' 误变数字);
        // 原值为 num/bool/null 或 NULL 开关开:维持嗅探/null 逻辑
        final Object? newVal;
        if (_nulls[i]) {
          newVal = null;
        } else if (original is String) {
          newVal = _ctls[i].text;
        } else {
          newVal = sniffRowValue(_ctls[i].text);
        }
        if (newVal != original) values[col.name] = newVal;
      }
      if (values.isEmpty) throw const _SheetError('没有修改任何值');
      final pk = <String, Object?>{
        for (final k in _structure.primaryKey) k: widget.original?[k],
      };
      final res = await api.put<Map<String, dynamic>>(
        '${widget.basePath}/rows',
        body: {'table': widget.table, 'pk': pk, 'values': values},
      );
      widget.onDone(res['sql'] as String? ?? '');
      return;
    }

    final values = <String, Object?>{};
    for (var i = 0; i < _structure.columns.length; i++) {
      final col = _structure.columns[i];
      final isPk = col.isPrimaryKey;
      // 自增主键留空 = 不传该列(服务端自增);其余列空串也传(服务端收空串)
      if (isPk && !_nulls[i] && _ctls[i].text.isEmpty) continue;
      values[col.name] = _nulls[i] ? null : sniffRowValue(_ctls[i].text);
    }
    if (values.isEmpty) throw const _SheetError('没有可提交的列,请至少填写一列');
    final res = await api.post<Map<String, dynamic>>(
      '${widget.basePath}/rows',
      body: {'table': widget.table, 'values': values},
    );
    widget.onDone(res['sql'] as String? ?? '');
  }

  @override
  Widget build(BuildContext context) {
    final isEdit = _isEdit;
    // 多列表单可能超出弹层高度:可滚动包裹(FormSheet 内部 Column(min) 自适应内容)
    return SingleChildScrollView(
      child: FormSheet(
        title: isEdit ? '编辑行 · ${widget.table}' : '插入行 · ${widget.table}',
        submitLabel: isEdit ? '保存' : '插入',
        onSubmit: _submit,
        children: [
          for (var i = 0; i < _structure.columns.length; i++)
            _fieldFor(i, isEdit && _structure.columns[i].isPrimaryKey),
        ],
      ),
    );
  }

  Widget _fieldFor(int i, bool pkLocked) {
    final col = _structure.columns[i];
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Flexible(
                child: Text(
                  col.name,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13, weight: FontWeight.w600),
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              const SizedBox(width: 6),
              Text(
                col.type,
                style: TextStyle(
                  fontSize: 11,
                  color: context.panel.textMuted,
                ),
              ),
              if (pkLocked) ...[
                const SizedBox(width: 6),
                const _Badge(label: 'PRI'),
              ],
              const Spacer(),
              if (!pkLocked) ...[
                Text(
                  'NULL',
                  style: TextStyle(fontSize: 11, color: context.panel.textMuted),
                ),
                SizedBox(
                  height: 28,
                  child: Switch(
                    value: _nulls[i],
                    onChanged: (v) => setState(() => _nulls[i] = v),
                  ),
                ),
              ],
            ],
          ),
          TextFormField(
            controller: _ctls[i],
            enabled: !pkLocked && !_nulls[i],
            style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
            decoration: InputDecoration(
              hintText: pkLocked
                  ? '主键(定位键,不可修改)'
                  : _nulls[i]
                  ? 'NULL'
                  : '值(true/false、数字自动识别)',
              isDense: true,
            ),
          ),
        ],
      ),
    );
  }
}

/// 小徽标(PRI)。
class _Badge extends StatelessWidget {
  const _Badge({required this.label});

  final String label;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
      decoration: BoxDecoration(
        color: context.panel.primary.withValues(alpha: 0.18),
        borderRadius: BorderRadius.circular(5),
      ),
      child: Text(
        label,
        style: TextStyle(
          fontSize: 9.5,
          height: 1.5,
          fontWeight: FontWeight.w600,
          color: context.panel.primary,
        ),
      ),
    );
  }
}
