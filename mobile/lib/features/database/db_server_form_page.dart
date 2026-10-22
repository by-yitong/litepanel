import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import 'db_models.dart';

/// 服务器表单(admin):POST /db/servers 或 PUT /db/servers/:id。
/// 编辑时 password 留空 = 保留旧密码;local 接入服务端固定 127.0.0.1、端口缺省 3306。
class ServerFormPage extends ConsumerStatefulWidget {
  const ServerFormPage({super.key, this.server});

  final DbServer? server; // null = 新增

  @override
  ConsumerState<ServerFormPage> createState() => _ServerFormPageState();
}

class _ServerFormPageState extends ConsumerState<ServerFormPage> {
  static const _defaultPort = 3306;

  final _formKey = GlobalKey<FormState>();
  late final TextEditingController _name;
  late final TextEditingController _container;
  late final TextEditingController _host;
  late final TextEditingController _port;
  late final TextEditingController _username;
  late final TextEditingController _password;
  late final TextEditingController _remark;
  late String _kind; // docker | remote | local
  bool _busy = false;
  String? _error;

  bool get _editing => widget.server != null;

  @override
  void initState() {
    super.initState();
    final s = widget.server;
    final port = s?.port ?? 0;
    _name = TextEditingController(text: s?.name ?? '');
    _container = TextEditingController(text: s?.containerName ?? '');
    _host = TextEditingController(text: s?.host ?? '');
    _port = TextEditingController(text: port > 0 ? '$port' : '$_defaultPort');
    _username = TextEditingController(text: s?.username ?? '');
    _password = TextEditingController();
    _remark = TextEditingController(text: s?.remark ?? '');
    _kind = s?.kind ?? 'docker';
  }

  @override
  void dispose() {
    _name.dispose();
    _container.dispose();
    _host.dispose();
    _port.dispose();
    _username.dispose();
    _password.dispose();
    _remark.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (!(_formKey.currentState?.validate() ?? false)) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    final body = <String, dynamic>{
      'name': _name.text.trim(),
      'kind': _kind,
      'username': _username.text.trim(),
      'password': _password.text, // 编辑时留空 = 服务端保留旧密码
      'remark': _remark.text.trim(),
    };
    switch (_kind) {
      case 'docker':
        body['containerName'] = _container.text.trim();
        body['host'] = '';
        body['port'] = 0;
      case 'remote':
        body['host'] = _host.text.trim();
        body['port'] = int.tryParse(_port.text.trim()) ?? _defaultPort;
      default: // local:服务端固定 127.0.0.1、忽略容器名,端口缺省 3306
        body['port'] = int.tryParse(_port.text.trim()) ?? _defaultPort;
    }
    try {
      final api = ref.read(apiClientProvider);
      if (_editing) {
        await api.put('/db/servers/${widget.server!.id}', body: body);
      } else {
        await api.post('/db/servers', body: body);
      }
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = e is ApiError ? e.message : e.toString(); // 400 校验失败原文
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: Text(_editing ? '编辑服务器' : '添加服务器')),
      body: Form(
        key: _formKey,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
          children: [
            TextFormField(
              controller: _name,
              style: const TextStyle(fontSize: 14),
              decoration: const InputDecoration(hintText: '名称'),
              validator: (v) => (v == null || v.trim().isEmpty) ? '请输入名称' : null,
            ),
            const SizedBox(height: 12),
            SegmentedButton<String>(
              segments: const [
                ButtonSegment(
                  value: 'docker',
                  icon: Icon(Icons.view_in_ar_outlined, size: 18),
                  label: Text('Docker'),
                ),
                ButtonSegment(
                  value: 'remote',
                  icon: Icon(Icons.dns_outlined, size: 18),
                  label: Text('远程'),
                ),
                ButtonSegment(
                  value: 'local',
                  icon: Icon(Icons.computer_outlined, size: 18),
                  label: Text('本机'),
                ),
              ],
              selected: {_kind},
              onSelectionChanged: (s) => setState(() => _kind = s.first),
            ),
            const SizedBox(height: 12),
            if (_kind == 'docker')
              TextFormField(
                controller: _container,
                style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                decoration: const InputDecoration(hintText: '容器名(如 mysql8)'),
                validator: (v) => (v == null || v.trim().isEmpty) ? '请输入容器名' : null,
              )
            else ...[
              if (_kind == 'local')
                Text(
                  '软件商店安装 MySQL/MariaDB 后自动接入;手动安装可探测 3306 端口后接入',
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                ),
              if (_kind == 'local') const SizedBox(height: 12),
              if (_kind == 'remote')
                TextFormField(
                  controller: _host,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                  decoration: const InputDecoration(hintText: '主机地址'),
                  validator: (v) => (v == null || v.trim().isEmpty) ? '请输入主机地址' : null,
                ),
              if (_kind == 'remote') const SizedBox(height: 12),
              TextFormField(
                controller: _port,
                style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(hintText: '端口(默认 3306)'),
                validator: (v) {
                  final p = int.tryParse(v?.trim() ?? '');
                  if (p == null || p < 1 || p > 65535) return '请输入 1-65535 之间的端口';
                  return null;
                },
              ),
            ],
            const SizedBox(height: 12),
            TextFormField(
              controller: _username,
              style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
              decoration: const InputDecoration(hintText: 'MySQL 用户名'),
              validator: (v) => (v == null || v.trim().isEmpty) ? '请输入 MySQL 用户名' : null,
            ),
            const SizedBox(height: 12),
            TextFormField(
              controller: _password,
              obscureText: true,
              style: const TextStyle(fontSize: 14),
              decoration: InputDecoration(
                hintText: _editing ? '密码(留空保留旧密码)' : 'MySQL 密码',
              ),
              validator: (v) =>
                  (!_editing && (v == null || v.isEmpty)) ? '请输入 MySQL 密码' : null,
            ),
            const SizedBox(height: 12),
            TextFormField(
              controller: _remark,
              style: const TextStyle(fontSize: 14),
              decoration: const InputDecoration(hintText: '备注(可选)'),
            ),
            if (_error != null) ...[
              const SizedBox(height: 8),
              Text(_error!, style: TextStyle(fontSize: 13, color: context.panel.error)),
            ],
            const SizedBox(height: 16),
            FilledButton(
              onPressed: _busy ? null : _submit,
              child: _busy
                  ? const SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                    )
                  : Text(_editing ? '保存' : '添加'),
            ),
          ],
        ),
      ),
    );
  }
}
