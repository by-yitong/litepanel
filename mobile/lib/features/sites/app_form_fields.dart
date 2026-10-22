import 'package:flutter/material.dart';

import '../../core/theme/theme.dart';

/// 站点建站的动态行编辑器(环境变量)。
/// 行内字段校验依赖外层 Form 的 validate();
/// collect() 必须在 Form.validate() 通过后调用。
// 注:原「端口映射/卷挂载」编辑器的消费方(应用表单页)已随「应用」入口下线删除。

class _EditorHeader extends StatelessWidget {
  const _EditorHeader(this.label, this.onAdd);

  final String label;
  final VoidCallback onAdd;

  @override
  Widget build(BuildContext context) {
    return Row(
      children: [
        Text(label,
            style: TextStyle(
                fontSize: 13, fontWeight: FontWeight.w600, color: context.panel.textPrimary)),
        const Spacer(),
        TextButton.icon(
          onPressed: onAdd,
          icon: const Icon(Icons.add, size: 16),
          label: const Text('添加', style: TextStyle(fontSize: 12)),
        ),
      ],
    );
  }
}

// --------------------------------------------------------------- 环境变量

/// 环境变量行:name / value(value 允许为空)。
class EnvVarListEditor extends StatefulWidget {
  const EnvVarListEditor({super.key, this.initial = const []});

  final List<Map<String, dynamic>> initial;

  @override
  State<EnvVarListEditor> createState() => EnvVarListEditorState();
}

class _EnvRow {
  _EnvRow({String name = '', String value = ''})
      : nameCtrl = TextEditingController(text: name),
        valueCtrl = TextEditingController(text: value);

  final TextEditingController nameCtrl;
  final TextEditingController valueCtrl;

  bool get isEmpty =>
      nameCtrl.text.trim().isEmpty && valueCtrl.text.trim().isEmpty;

  void dispose() {
    nameCtrl.dispose();
    valueCtrl.dispose();
  }
}

class EnvVarListEditorState extends State<EnvVarListEditor> {
  late final List<_EnvRow> _rows = [
    for (final e in widget.initial)
      _EnvRow(name: '${e['name'] ?? ''}', value: '${e['value'] ?? ''}'),
  ];

  @override
  void dispose() {
    for (final r in _rows) {
      r.dispose();
    }
    super.dispose();
  }

  void _add() => setState(() => _rows.add(_EnvRow()));

  void _removeAt(int i) {
    setState(() {
      _rows.removeAt(i).dispose();
    });
  }

  List<Map<String, dynamic>> collect() => [
        for (final r in _rows)
          if (!r.isEmpty)
            {
              'name': r.nameCtrl.text.trim(),
              'value': r.valueCtrl.text.trim(),
            },
      ];

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        _EditorHeader('环境变量', _add),
        if (_rows.isEmpty)
          Padding(
            padding: EdgeInsets.only(bottom: 6),
            child: Text('不设置环境变量',
                style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
          ),
        for (var i = 0; i < _rows.length; i++) _row(i),
      ],
    );
  }

  Widget _row(int i) {
    final r = _rows[i];
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Row(
        children: [
          Expanded(
            child: TextFormField(
              controller: r.nameCtrl,
              decoration: const InputDecoration(hintText: '变量名'),
              validator: (v) {
                final name = (v ?? '').trim();
                final value = r.valueCtrl.text.trim();
                if (name.isEmpty && value.isEmpty) return null;
                if (name.isEmpty) return '请填写变量名';
                return null;
              },
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: TextFormField(
              controller: r.valueCtrl,
              decoration: const InputDecoration(hintText: '值(可为空)'),
            ),
          ),
          IconButton(
            visualDensity: VisualDensity.compact,
            icon: const Icon(Icons.remove_circle_outline, size: 20),
            color: context.panel.textMuted,
            onPressed: () => _removeAt(i),
          ),
        ],
      ),
    );
  }
}
