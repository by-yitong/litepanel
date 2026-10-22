import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

const List<String> _runtimeNames = <String>['node', 'python', 'java', 'go', 'php'];

const Map<String, String> _runtimeLabels = <String, String>{
  'node': 'Node.js',
  'python': 'Python',
  'java': 'Java',
  'go': 'Go',
  'php': 'PHP',
};

/// 安装运行环境(admin):名称 → 拉取远端版本列表 → 选版本安装。
class RuntimeInstallPage extends ConsumerStatefulWidget {
  const RuntimeInstallPage({super.key});

  @override
  ConsumerState<RuntimeInstallPage> createState() => _RuntimeInstallPageState();
}

class _RuntimeInstallPageState extends ConsumerState<RuntimeInstallPage> {
  final _formKey = GlobalKey<FormState>();
  String? _name;
  List<String>? _versions;
  bool _loadingVersions = false;
  String? _versionsError;
  String? _version;
  bool _submitting = false;
  String? _error;

  Future<void> _loadVersions(String name) async {
    setState(() {
      _loadingVersions = true;
      _versionsError = null;
      _versions = null;
      _version = null;
    });
    try {
      final list = await ref
          .read(apiClientProvider)
          .get<List<dynamic>>('/runtimes/remote', query: {'name': name});
      if (!mounted) return;
      final versions = list
          .whereType<Map>()
          .map((e) => (e['version'] as String?) ?? '')
          .where((v) => v.isNotEmpty)
          .toList();
      setState(() {
        _versions = versions;
        _loadingVersions = false;
        _version = versions.isNotEmpty ? versions.first : null;
      });
    } catch (e) {
      // 502 版本源不可用等,展示原文 + 重试
      if (!mounted) return;
      setState(() {
        _versionsError = e.toString();
        _loadingVersions = false;
      });
    }
  }

  Future<void> _submit() async {
    if (!_formKey.currentState!.validate()) return;
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      await ref.read(apiClientProvider).post('/runtimes', body: {
        'name': _name,
        'version': _version,
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _submitting = false;
        _error = e.toString();
      });
      return;
    }
    if (!mounted) return;
    Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('安装运行环境')),
      body: Form(
        key: _formKey,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
          children: [
            PanelSection(
              icon: Icons.memory_outlined,
              title: '环境类型',
              child: DropdownButtonFormField<String>(
                initialValue: _name,
                hint: const Text('选择环境'),
                decoration: const InputDecoration(),
                items: [
                  for (final n in _runtimeNames)
                    DropdownMenuItem<String>(
                      value: n,
                      child: Text(_runtimeLabels[n] ?? n),
                    ),
                ],
                validator: (v) => v == null ? '请选择环境类型' : null,
                onChanged: (v) {
                  setState(() => _name = v);
                  if (v != null) _loadVersions(v);
                },
              ),
            ),
            const SizedBox(height: 12),
            PanelSection(
              icon: Icons.tag_outlined,
              title: '版本',
              child: _versionArea(),
            ),
            if (_error != null) ...[
              const SizedBox(height: 12),
              Text(_error!,
                  style: TextStyle(fontSize: 13, color: context.panel.error)),
            ],
            const SizedBox(height: 16),
            FilledButton(
              onPressed: _submitting ? null : _submit,
              child: _submitting
                  ? const SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white))
                  : const Text('开始安装'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _versionArea() {
    if (_name == null) {
      return Text('请先选择环境类型',
          style: TextStyle(fontSize: 12.5, color: context.panel.textMuted));
    }
    if (_loadingVersions) {
      return const Padding(
        padding: EdgeInsets.symmetric(vertical: 12),
        child: Center(
            child: SizedBox(
                width: 20, height: 20, child: CircularProgressIndicator(strokeWidth: 2))),
      );
    }
    if (_versionsError != null) {
      return Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('版本列表拉取失败:$_versionsError',
              style: TextStyle(fontSize: 12, color: context.panel.error)),
          TextButton.icon(
            onPressed: () => _loadVersions(_name!),
            icon: const Icon(Icons.refresh, size: 16),
            label: const Text('重试'),
          ),
        ],
      );
    }
    final versions = _versions ?? const <String>[];
    if (versions.isEmpty) {
      return Text('该环境暂无可用版本',
          style: TextStyle(fontSize: 12.5, color: context.panel.textMuted));
    }
    return DropdownButtonFormField<String>(
      initialValue: versions.contains(_version) ? _version : null,
      hint: const Text('选择版本(新 → 旧)'),
      decoration: const InputDecoration(),
      items: [
        for (final v in versions)
          DropdownMenuItem<String>(value: v, child: Text(v, style: monoStyle(color: context.panel.textPrimary, fontSize: 14))),
      ],
      validator: (v) => v == null ? '请选择版本' : null,
      onChanged: (v) => setState(() => _version = v),
    );
  }
}
