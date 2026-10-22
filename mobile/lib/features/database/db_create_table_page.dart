import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_table_models.dart';

/// 建表字段表单态(控制器 + 开关),随列卡片增删。
class _ColumnForm {
  _ColumnForm({
    required this.types,
    String name = '',
    required this.type,
    String length = '',
    String defaultValue = '',
    String comment = '',
    this.primaryKey = false,
    this.autoIncrement = false,
  }) : nameCtrl = TextEditingController(text: name),
       lengthCtrl = TextEditingController(text: length),
       defaultCtrl = TextEditingController(text: defaultValue),
       commentCtrl = TextEditingController(text: comment);

  final List<String> types;
  final TextEditingController nameCtrl;
  final TextEditingController lengthCtrl;
  final TextEditingController defaultCtrl;
  final TextEditingController commentCtrl;
  String type;
  bool nullable = false; // 新增列初始不允许 NULL,由界面开关修改
  bool primaryKey;
  bool autoIncrement;

  Map<String, dynamic> toBody() => {
    'name': nameCtrl.text.trim(),
    'type': type,
    'length': lengthCtrl.text.trim(),
    'nullable': nullable,
    'primaryKey': primaryKey,
    'autoIncrement': autoIncrement,
    // default=null 表示无默认,否则 SQL 文本
    'default': defaultCtrl.text.trim().isEmpty ? null : defaultCtrl.text.trim(),
    'comment': commentCtrl.text.trim(),
  };

  void dispose() {
    nameCtrl.dispose();
    lengthCtrl.dispose();
    defaultCtrl.dispose();
    commentCtrl.dispose();
  }
}

/// 新建表页:表名 + 注释 + 动态列编辑器(1..64 列,类型下拉按 engine 白名单)。
/// 提交前客户端校验(标识符/去重/长度格式/默认值/自增必须主键/注释长度),
/// 客户端/服务端错误均在提交按钮上方错误区直出;成功 pop 并携带响应 sql。
class DbCreateTablePage extends ConsumerStatefulWidget {
  const DbCreateTablePage({
    super.key,
    required this.basePath,
    required this.engine,
  });

  final String basePath;
  final DbEngine engine;

  @override
  ConsumerState<DbCreateTablePage> createState() => _DbCreateTablePageState();
}

class _DbCreateTablePageState extends ConsumerState<DbCreateTablePage> {
  static const _maxColumns = 64;

  final _formKey = GlobalKey<FormState>();
  late final List<String> _types;
  final _nameCtrl = TextEditingController();
  final _commentCtrl = TextEditingController();
  final List<_ColumnForm> _columns = [];
  bool _busy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _types = dbColumnTypesFor(widget.engine);
    // 默认一列自增主键(按 engine 习惯:pg 用 BIGSERIAL,其余 INTEGER/BIGINT)
    _columns.add(
      _ColumnForm(
        types: _types,
        name: 'id',
        type: switch (widget.engine) {
          DbEngine.pg => 'BIGSERIAL',
          DbEngine.mysql => 'BIGINT',
          DbEngine.sqlite => 'INTEGER',
        },
        primaryKey: true,
        autoIncrement: true,
      ),
    );
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    _commentCtrl.dispose();
    for (final c in _columns) {
      c.dispose();
    }
    super.dispose();
  }

  /// 提交前跨字段校验(字段级校验由各输入框 validator 负责)。
  String? _crossValidate() {
    if (_columns.isEmpty) return '至少需要 1 个字段';
    if (_columns.length > _maxColumns) return '字段数不能超过 64';
    final seen = <String>{};
    for (final c in _columns) {
      final name = c.nameCtrl.text.trim();
      if (!seen.add(name)) return '字段名重复:"$name"';
      if (c.autoIncrement && !c.primaryKey) return '自增字段必须同时是主键:"$name"';
    }
    return null;
  }

  /// POST $base/tables {name, comment, columns[...]};错误页内直出,成功 pop 携带 sql。
  Future<void> _submit() async {
    if (_busy) return;
    if (!(_formKey.currentState?.validate() ?? false)) return;
    final cross = _crossValidate();
    if (cross != null) {
      setState(() => _error = cross);
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>(
            '${widget.basePath}/tables',
            body: {
              'name': _nameCtrl.text.trim(),
              'comment': _commentCtrl.text.trim(),
              'columns': [for (final c in _columns) c.toBody()],
            },
          );
      if (!mounted) return;
      Navigator.of(context).pop(res['sql'] as String? ?? '');
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = e is ApiError ? e.message : e.toString();
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('新建表')),
      body: Form(
        key: _formKey,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
          children: [
            PanelCard(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const SectionTitle(
                    icon: Icons.table_chart_outlined,
                    title: '表信息',
                  ),
                  const SizedBox(height: 12),
                  TextFormField(
                    controller: _nameCtrl,
                    style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                    decoration: const InputDecoration(hintText: '表名'),
                    validator: (v) => tableIdentifierValidator(v, label: '表名'),
                  ),
                  const SizedBox(height: 12),
                  TextFormField(
                    controller: _commentCtrl,
                    style: const TextStyle(fontSize: 14),
                    decoration: const InputDecoration(hintText: '表注释(可空)'),
                    validator: tableCommentValidator,
                  ),
                  if (widget.engine == DbEngine.sqlite) ...[
                    const SizedBox(height: 8),
                    Text(
                      'SQLite 无表注释,该字段将被服务端忽略',
                      style: TextStyle(
                        fontSize: 12,
                        color: context.panel.textMuted,
                      ),
                    ),
                  ],
                ],
              ),
            ),
            const SizedBox(height: 12),
            for (var i = 0; i < _columns.length; i++) ...[
              _columnCard(i),
              const SizedBox(height: 10),
            ],
            OutlinedButton.icon(
              onPressed: _columns.length >= _maxColumns
                  ? null
                  : () => setState(
                      () => _columns.add(
                        _ColumnForm(
                          types: _types,
                          name: '',
                          type: _types.first,
                        ),
                      ),
                    ),
              style: OutlinedButton.styleFrom(
                minimumSize: const Size.fromHeight(44),
              ),
              icon: const Icon(Icons.add, size: 18),
              label: Text(
                _columns.length >= _maxColumns ? '最多 $_maxColumns 个字段' : '添加字段',
              ),
            ),
            const SizedBox(height: 16),
            if (_error != null) ...[
              Text(
                _error!,
                style: TextStyle(fontSize: 13, color: context.panel.error),
                maxLines: 4,
                overflow: TextOverflow.ellipsis,
              ),
              const SizedBox(height: 12),
            ],
            FilledButton.icon(
              onPressed: _busy ? null : _submit,
              icon: _busy
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(
                        strokeWidth: 2,
                        color: Colors.white,
                      ),
                    )
                  : const Icon(Icons.check, size: 18),
              label: const Text('创建表'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _columnCard(int index) {
    final c = _columns[index];
    return PanelCard(
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                '字段 ${index + 1}',
                style: const TextStyle(
                  fontSize: 13,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const Spacer(),
              if (_columns.length > 1)
                IconButton(
                  tooltip: '删除该字段',
                  icon: Icon(
                    Icons.delete_outline,
                    size: 18,
                    color: context.panel.error,
                  ),
                  padding: EdgeInsets.zero,
                  visualDensity: VisualDensity.compact,
                  onPressed: () => setState(() {
                    _columns.removeAt(index).dispose();
                  }),
                ),
            ],
          ),
          TextFormField(
            controller: c.nameCtrl,
            style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
            decoration: const InputDecoration(hintText: '字段名'),
            validator: (v) => tableIdentifierValidator(v, label: '字段名'),
          ),
          const SizedBox(height: 10),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: DropdownButtonFormField<String>(
                  initialValue: c.type,
                  isDense: true,
                  decoration: const InputDecoration(hintText: '类型'),
                  items: [
                    for (final t in c.types)
                      DropdownMenuItem(
                        value: t,
                        child: Text(t, style: monoStyle(color: context.panel.textPrimary, fontSize: 13)),
                      ),
                  ],
                  onChanged: (v) => setState(() => c.type = v ?? c.type),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: TextFormField(
                  controller: c.lengthCtrl,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                  decoration: const InputDecoration(
                    hintText: '长度(如 200 / 10,2)',
                  ),
                  validator: columnLengthValidator,
                ),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Row(
            children: [
              _switchCell(
                '允许 NULL',
                c.nullable,
                (v) => setState(() => c.nullable = v),
              ),
              _switchCell(
                '主键',
                c.primaryKey,
                (v) => setState(() {
                  c.primaryKey = v;
                  // 自增必须主键:关主键时顺带关自增
                  if (!v) c.autoIncrement = false;
                }),
              ),
              _switchCell(
                '自增',
                c.autoIncrement,
                (v) => setState(() {
                  c.autoIncrement = v;
                  // 自增必须主键:开自增时顺带开主键
                  if (v) c.primaryKey = true;
                }),
              ),
            ],
          ),
          const SizedBox(height: 10),
          TextFormField(
            controller: c.defaultCtrl,
            style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
            decoration: const InputDecoration(
              hintText: '默认值(可空,SQL 文本如 CURRENT_TIMESTAMP)',
            ),
            validator: columnDefaultValueValidator,
          ),
          const SizedBox(height: 10),
          TextFormField(
            controller: c.commentCtrl,
            style: const TextStyle(fontSize: 14),
            decoration: const InputDecoration(hintText: '字段注释(可空)'),
            validator: tableCommentValidator,
          ),
        ],
      ),
    );
  }

  Widget _switchCell(String label, bool value, ValueChanged<bool> onChanged) {
    return Expanded(
      child: Row(
        children: [
          Flexible(
            child: Text(
              label,
              style: TextStyle(fontSize: 12, color: context.panel.textMuted),
              overflow: TextOverflow.ellipsis,
            ),
          ),
          SizedBox(
            height: 28,
            child: Switch(value: value, onChanged: onChanged),
          ),
        ],
      ),
    );
  }
}
