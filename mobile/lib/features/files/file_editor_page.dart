import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 文本文件编辑页:GET /files/content 读取,PUT /files/content 保存。
class FileEditorPage extends ConsumerStatefulWidget {
  const FileEditorPage({super.key, required this.path, required this.name});

  final String path;
  final String name;

  @override
  ConsumerState<FileEditorPage> createState() => _FileEditorPageState();
}

class _FileEditorPageState extends ConsumerState<FileEditorPage> {
  final _ctrl = TextEditingController();
  bool _loading = true;
  bool _saving = false;
  bool _dirty = false;
  String? _error;

  ApiClient get _api => ref.read(apiClientProvider);

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  void _toast(String msg) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final d = await _api.get<Map<String, dynamic>>('/files/content',
          query: {'path': widget.path});
      final content = d['content'] as String? ?? '';
      if (!mounted) return;
      setState(() {
        _ctrl.text = content;
        _loading = false;
        _dirty = false;
      });
    } on ApiError catch (e) {
      if (!mounted) return;
      if (e.code == 400) {
        // 二进制 / 超 2MB / 是目录:提示原文并关闭
        ScaffoldMessenger.of(context)
          ..hideCurrentSnackBar()
          ..showSnackBar(SnackBar(content: Text(e.message)));
        Navigator.of(context).pop();
        return;
      }
      setState(() {
        _loading = false;
        _error = e.message;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = '加载失败';
      });
    }
  }

  Future<void> _save() async {
    if (!_dirty || _saving) return;
    setState(() => _saving = true);
    try {
      await _api.put('/files/content',
          body: {'path': widget.path, 'content': _ctrl.text});
      if (!mounted) return;
      setState(() {
        _dirty = false;
        _saving = false;
      });
      _toast('已保存');
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() => _saving = false);
      _toast(e.message);
    } catch (e) {
      if (!mounted) return;
      setState(() => _saving = false);
      _toast('保存失败');
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(widget.name, maxLines: 1, overflow: TextOverflow.ellipsis),
        actions: [
          Padding(
            padding: const EdgeInsets.only(right: 8),
            child: TextButton(
              onPressed: (_dirty && !_loading && _error == null && !_saving)
                  ? _save
                  : null,
              child: _saving
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Text('保存'),
            ),
          ),
        ],
      ),
      body: _loading
          ? const Center(child: CircularProgressIndicator(strokeWidth: 2))
          : _error != null
              ? ErrorRetry(message: _error!, onRetry: _load)
              : Padding(
                  padding: const EdgeInsets.fromLTRB(12, 8, 12, 12),
                  child: TextField(
                    controller: _ctrl,
                    maxLines: null,
                    expands: true,
                    textAlignVertical: TextAlignVertical.top,
                    keyboardType: TextInputType.multiline,
                    style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
                    onChanged: (_) {
                      if (!_dirty) setState(() => _dirty = true);
                    },
                    decoration: const InputDecoration(
                      hintText: '空文件',
                      border: InputBorder.none,
                    ),
                  ),
                ),
    );
  }
}
