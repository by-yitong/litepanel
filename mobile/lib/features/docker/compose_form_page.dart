import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'compose_page.dart';

/// 新建编排初始模板。
const String kComposeTemplate = '''
services:
  app:
    image: nginx:1.27
    ports:
      - "8080:80"
''';

/// 新建/编辑编排(全屏表单页):新建 = 名称 + 内容编辑器,POST 创建;
/// 编辑 = 名称锁定,initState 拉取内容,PUT 保存。外部编排不可编辑 /
/// 不存在时 ErrorRetry,可返回。
class ComposeFormPage extends ConsumerStatefulWidget {
  const ComposeFormPage({super.key, this.editing});

  /// 非空 = 编辑该编排;null = 新建。
  final String? editing;

  @override
  ConsumerState<ComposeFormPage> createState() => _ComposeFormPageState();
}

class _ComposeFormPageState extends ConsumerState<ComposeFormPage> {
  late final TextEditingController _nameCtrl;
  late final TextEditingController _contentCtrl;

  bool _loading = false; // 编辑模式加载内容中
  String? _loadError; // 加载失败(400 外部编排不可编辑 / 404 不存在等)
  bool _submitting = false;
  String? _nameError;
  String? _contentError;

  bool get _isEdit => widget.editing != null;

  @override
  void initState() {
    super.initState();
    if (_isEdit) {
      _nameCtrl = TextEditingController(text: widget.editing);
      _contentCtrl = TextEditingController();
      _load();
    } else {
      _nameCtrl = TextEditingController();
      _contentCtrl = TextEditingController(text: kComposeTemplate);
    }
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    _contentCtrl.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _loadError = null;
    });
    try {
      final d = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
            '/docker/compose/${widget.editing}',
          );
      if (!mounted) return;
      setState(() {
        _contentCtrl.text = (d['content'] ?? '').toString();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _loadError = e is ApiError ? e.message : e.toString();
      });
    }
  }

  Future<void> _submit() async {
    final name = _isEdit ? widget.editing! : _nameCtrl.text.trim();
    final content = _contentCtrl.text;
    final err = validateComposeForm(name, content);
    if (err != null) {
      // 就地 errorText:名称未过正则 → 标在名称框,否则标在内容区
      setState(() {
        _nameError = kComposeNameRegExp.hasMatch(name) ? null : err;
        _contentError = kComposeNameRegExp.hasMatch(name) ? err : null;
      });
      return;
    }
    setState(() => _submitting = true);
    try {
      final api = ref.read(apiClientProvider);
      if (_isEdit) {
        await api.put<Map<String, dynamic>>('/docker/compose/$name',
            body: {'content': content});
      } else {
        await api.post<Map<String, dynamic>>('/docker/compose',
            body: {'name': name, 'content': content});
      }
      if (!mounted) return;
      final messenger = ScaffoldMessenger.of(context);
      final message = _isEdit ? '已保存' : '编排已创建,可启动生效';
      Navigator.of(context).pop();
      messenger
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(content: Text(message)));
    } catch (e) {
      if (!mounted) return;
      setState(() => _submitting = false);
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(
            SnackBar(content: Text(e is ApiError ? e.message : e.toString())));
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(_isEdit ? '编辑编排' : '新建编排'),
        actions: [
          TextButton(
            onPressed: _submitting ? null : _submit,
            child: _submitting
                ? const SizedBox(
                    width: 18,
                    height: 18,
                    child:
                        CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                  )
                : Text(_isEdit ? '保存' : '创建'),
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_loadError != null) {
      return ErrorRetry(message: _loadError!, onRetry: _load);
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
          child: _nameField(),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
          child: Text('编排内容(docker-compose.yml)',
              style:
                  TextStyle(fontSize: 12, color: context.panel.textMuted)),
        ),
        if (_contentError != null)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 6, 16, 0),
            child: Text(_contentError!,
                style:
                    TextStyle(fontSize: 12, color: context.panel.error)),
          ),
        const SizedBox(height: 8),
        Expanded(child: _contentField()),
        const SizedBox(height: 16),
      ],
    );
  }

  Widget _nameField() {
    if (_isEdit) {
      // 名称锁定展示(创建后不可改)
      return TextFormField(
        initialValue: widget.editing,
        enabled: false,
        style: monoStyle(color: context.panel.textMuted),
        decoration: const InputDecoration(labelText: '名称(不可修改)'),
      );
    }
    return TextFormField(
      controller: _nameCtrl,
      style: monoStyle(color: context.panel.textPrimary),
      decoration: InputDecoration(
        hintText: '如 blog',
        labelText: '名称',
        errorText: _nameError,
      ),
      onChanged: (_) {
        if (_nameError != null) setState(() => _nameError = null);
      },
    );
  }

  Widget _contentField() {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16),
      child: TextField(
        controller: _contentCtrl,
        maxLines: null,
        expands: true,
        textAlignVertical: TextAlignVertical.top,
        style: monoStyle(fontSize: 13, color: context.panel.textPrimary),
        decoration: const InputDecoration(
          hintText: 'services:\n  app:\n    image: nginx:1.27',
        ),
        onChanged: (_) {
          if (_contentError != null) setState(() => _contentError = null);
        },
      ),
    );
  }
}
