import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 商店应用安装表单(按 GET /store/apps/:id 模板动态生成 env / ports)。
class StoreInstallPage extends ConsumerStatefulWidget {
  const StoreInstallPage({super.key, required this.appId, required this.appName});

  final String appId;
  final String appName;

  @override
  ConsumerState<StoreInstallPage> createState() => _StoreInstallPageState();
}

class _StoreInstallPageState extends ConsumerState<StoreInstallPage> {
  final _formKey = GlobalKey<FormState>();
  final _nameCtrl = TextEditingController();

  Map<String, dynamic>? _detail;
  bool _loading = true;
  String? _loadError;

  List<String> _versionKeys = const [];
  String? _version;
  List<Map<String, dynamic>> _envDefs = const [];
  Map<String, TextEditingController> _envCtrls = {};
  List<Map<String, dynamic>> _portDefs = const [];
  List<TextEditingController> _portCtrls = [];
  List<int> _origHosts = const [];

  bool _submitting = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _loadDetail();
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    for (final c in _envCtrls.values) {
      c.dispose();
    }
    for (final c in _portCtrls) {
      c.dispose();
    }
    super.dispose();
  }

  Future<void> _loadDetail() async {
    setState(() {
      _loading = true;
      _loadError = null;
    });
    try {
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/store/apps/${widget.appId}');
      if (!mounted) return;
      final keys = ((d['versions'] as Map?) ?? const {})
          .keys
          .map((k) => k.toString())
          .toList();
      setState(() {
        _detail = d;
        _versionKeys = keys;
        _loading = false;
        if (keys.isNotEmpty) _applyVersion(keys.first);
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loadError = e.toString();
        _loading = false;
      });
    }
  }

  /// 切换版本:按模板重建 env 输入与端口行(default 预填,host 预填模板值)。
  void _applyVersion(String v) {
    final versions = ((_detail?['versions'] as Map?) ?? const {}).cast<String, dynamic>();
    final tpl = (versions[v] as Map?) ?? const {};
    final envDefs = ((tpl['env'] as List?) ?? const [])
        .whereType<Map>()
        .map((e) => e.cast<String, dynamic>())
        .toList();
    final portDefs = ((tpl['ports'] as List?) ?? const [])
        .whereType<Map>()
        .map((e) => e.cast<String, dynamic>())
        .toList();

    for (final c in _envCtrls.values) {
      c.dispose();
    }
    for (final c in _portCtrls) {
      c.dispose();
    }
    _envCtrls = {
      for (final e in envDefs)
        (e['name'] as String): TextEditingController(text: (e['default'] as String?) ?? ''),
    };
    _portCtrls = [
      for (final p in portDefs)
        TextEditingController(text: ((p['host'] as num?)?.toInt() ?? 0).toString()),
    ];
    _origHosts = [for (final p in portDefs) (p['host'] as num?)?.toInt() ?? 0];
    _envDefs = envDefs;
    _portDefs = portDefs;
    _version = v;
  }

  static String _random16() {
    const chars =
        'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789';
    final r = Random();
    return List.generate(16, (_) => chars[r.nextInt(chars.length)]).join();
  }

  String? _hostValidator(String? v) {
    final t = (v ?? '').trim();
    if (t.isEmpty) return null; // 留空用模板端口
    final n = int.tryParse(t);
    if (n == null || n < 1 || n > 65535) return '端口须为 1-65535';
    return null;
  }

  Future<void> _submit() async {
    if (!_formKey.currentState!.validate()) return;
    final env = <String, String>{
      for (final e in _envDefs)
        if (_envCtrls[e['name'] as String]!.text.trim().isNotEmpty)
          (e['name'] as String): _envCtrls[e['name'] as String]!.text.trim(),
    };
    final body = <String, dynamic>{
      'appId': widget.appId,
      'version': _version,
      'name': _nameCtrl.text.trim(),
      if (env.isNotEmpty) 'env': env,
    };
    // ports 仅用户改过才传(整体替换模板端口)
    final modified = <int>[];
    for (var i = 0; i < _portCtrls.length; i++) {
      if (_portCtrls[i].text.trim() != _origHosts[i].toString()) modified.add(i);
    }
    if (modified.isNotEmpty) {
      final ports = <Map<String, dynamic>>[];
      for (var i = 0; i < _portCtrls.length; i++) {
        final t = _portCtrls[i].text.trim();
        final host = t.isEmpty ? _origHosts[i] : int.parse(t);
        ports.add({
          'host': host,
          'container': (_portDefs[i]['container'] as num?)?.toInt() ?? 0,
          'protocol': (_portDefs[i]['protocol'] as String?) ?? 'tcp',
        });
      }
      body['ports'] = ports;
    }
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      // 400(未安装 Docker / 名称冲突等)错误提示原文
      await ref.read(apiClientProvider).post('/store/install', body: body);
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
      appBar: AppBar(title: Text('安装 ${widget.appName}')),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_loadError != null) {
      return ErrorRetry(message: _loadError!, onRetry: _loadDetail);
    }
    final detail = _detail ?? const <String, dynamic>{};
    final description = (detail['description'] as String?) ?? '';
    return Form(
      key: _formKey,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          if (description.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: Text(description,
                  style:
                      TextStyle(fontSize: 12.5, color: context.panel.textMuted)),
            ),
          PanelSection(
            icon: Icons.info_outline,
            title: '基本信息',
            child: Column(
              children: [
                TextFormField(
                  controller: _nameCtrl,
                  decoration: const InputDecoration(
                      labelText: '实例名 *', hintText: '全局唯一,如 my-minio'),
                  validator: (v) =>
                      (v == null || v.trim().isEmpty) ? '请输入实例名' : null,
                ),
                const SizedBox(height: 12),
                DropdownButtonFormField<String>(
                  initialValue: _versionKeys.contains(_version) ? _version : null,
                  decoration: const InputDecoration(labelText: '版本 *'),
                  items: [
                    for (final v in _versionKeys)
                      DropdownMenuItem<String>(
                          value: v, child: Text(v, style: monoStyle(color: context.panel.textPrimary, fontSize: 14))),
                  ],
                  onChanged: (v) =>
                      setState(() => _applyVersion(v ?? _versionKeys.first)),
                ),
              ],
            ),
          ),
          if (_envDefs.isNotEmpty) ...[
            const SizedBox(height: 12),
            PanelSection(
              icon: Icons.tune,
              title: '环境变量',
              child: Column(
                children: [
                  for (final e in _envDefs) ...[
                    _envField(e),
                    const SizedBox(height: 12),
                  ],
                ],
              ),
            ),
          ],
          if (_portDefs.isNotEmpty) ...[
            const SizedBox(height: 12),
            PanelSection(
              icon: Icons.settings_ethernet,
              title: '端口映射',
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('host 端口可修改;留空用模板端口。容器端口与协议只读。',
                      style: TextStyle(fontSize: 11.5, color: context.panel.textMuted)),
                  const SizedBox(height: 10),
                  for (var i = 0; i < _portDefs.length; i++) ...[
                    _portRow(i),
                    if (i != _portDefs.length - 1) const SizedBox(height: 10),
                  ],
                ],
              ),
            ),
          ],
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
                : const Text('安装'),
          ),
        ],
      ),
    );
  }

  Widget _envField(Map<String, dynamic> def) {
    final name = (def['name'] as String?) ?? '';
    final label = (def['label'] as String?) ?? name;
    final required = def['required'] == true;
    final generate = def['generate'] == true;
    final hasDefault = ((def['default'] as String?) ?? '').isNotEmpty;
    return TextFormField(
      controller: _envCtrls[name],
      decoration: InputDecoration(
        labelText: '$label${required ? ' *' : ''}',
        helperText: name,
        suffixIcon: generate
            ? IconButton(
                tooltip: '随机生成 16 位',
                icon: const Icon(Icons.auto_fix_high, size: 18),
                onPressed: () =>
                    setState(() => _envCtrls[name]!.text = _random16()),
              )
            : null,
      ),
      validator: (v) =>
          (required && !generate && !hasDefault && (v == null || v.trim().isEmpty))
              ? '$label 为必填项'
              : null,
    );
  }

  Widget _portRow(int i) {
    final def = _portDefs[i];
    final container = (def['container'] as num?)?.toInt() ?? 0;
    final protocol = (def['protocol'] as String?) ?? 'tcp';
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Expanded(
          child: TextFormField(
            controller: _portCtrls[i],
            keyboardType: TextInputType.number,
            decoration: const InputDecoration(labelText: '宿主机端口', hintText: '留空用模板端口'),
            validator: _hostValidator,
          ),
        ),
        const SizedBox(width: 10),
        Expanded(
          child: InputDecorator(
            decoration: const InputDecoration(labelText: '容器端口/协议'),
            child: Text('$container/$protocol',
                style: monoStyle(fontSize: 13, color: context.panel.textMuted)),
          ),
        ),
      ],
    );
  }
}
