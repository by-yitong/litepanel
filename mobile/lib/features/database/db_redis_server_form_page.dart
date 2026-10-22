import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import 'db_redis_models.dart';

/// Redis 服务器表单(admin):POST /db/redis/servers 或 PUT /db/redis/servers/:id。
/// 密码语义:新密码非空 → 更新;留空且未开「清空密码」→ 保留旧密码;留空且开启 → 置空。
/// local 接入由软件商店安装后自动接入,服务端固定 127.0.0.1、端口 6379。
class RedisServerFormPage extends ConsumerStatefulWidget {
  const RedisServerFormPage({super.key, this.server});

  final RedisServer? server; // null = 新增

  @override
  ConsumerState<RedisServerFormPage> createState() => _RedisServerFormPageState();
}

class _RedisServerFormPageState extends ConsumerState<RedisServerFormPage> {
  static const _defaultPort = 6379;

  final _formKey = GlobalKey<FormState>();
  late final TextEditingController _name;
  late final TextEditingController _container;
  late final TextEditingController _host;
  late final TextEditingController _port;
  late final TextEditingController _password;
  late final TextEditingController _remark;
  late String _kind; // docker | remote | local
  bool _clearPassword = false;
  bool _busy = false;
  String? _error;
  bool _testing = false;
  String? _testMessage; // 测试连接结果
  bool _testOk = false;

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
    _password.dispose();
    _remark.dispose();
    super.dispose();
  }

  /// 测试连接:POST /db/redis/servers/:id/test → {message}(仅编辑态可用)。
  Future<void> _test() async {
    setState(() {
      _testing = true;
      _testMessage = null;
    });
    try {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/db/redis/servers/${widget.server!.id}/test');
      if (!mounted) return;
      setState(() {
        _testing = false;
        _testOk = true;
        _testMessage = res['message'] as String? ?? '连接成功';
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _testing = false;
        _testOk = false;
        _testMessage = e is ApiError ? e.message : e.toString();
      });
    }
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
      'password': _password.text, // 编辑时留空 = 服务端保留旧密码
      'remark': _remark.text.trim(),
    };
    if (_editing) body['clearPassword'] = _clearPassword && _password.text.isEmpty;
    switch (_kind) {
      case 'docker':
        body['containerName'] = _container.text.trim();
        body['host'] = '';
        body['port'] = 0;
      case 'remote':
        body['host'] = _host.text.trim();
        body['port'] = int.tryParse(_port.text.trim()) ?? _defaultPort;
      default: // local:服务端固定 127.0.0.1、忽略容器名,端口留空落默认 6379
        body['host'] = '';
        body['containerName'] = '';
        body['port'] = int.tryParse(_port.text.trim()) ?? _defaultPort;
    }
    try {
      final api = ref.read(apiClientProvider);
      if (_editing) {
        await api.put('/db/redis/servers/${widget.server!.id}', body: body);
      } else {
        await api.post('/db/redis/servers', body: body);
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
      appBar: AppBar(title: Text(_editing ? '编辑 Redis 实例' : '添加 Redis 实例')),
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
                decoration: const InputDecoration(hintText: '容器名(如 redis7)'),
                validator: (v) => (v == null || v.trim().isEmpty) ? '请输入容器名' : null,
              )
            else if (_kind == 'remote') ...[
              TextFormField(
                controller: _host,
                style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                decoration: const InputDecoration(hintText: '主机地址'),
                validator: (v) => (v == null || v.trim().isEmpty) ? '请输入主机地址' : null,
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: _port,
                style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(hintText: '端口(默认 6379)'),
                validator: (v) {
                  final p = int.tryParse(v?.trim() ?? '');
                  if (p == null || p < 1 || p > 65535) return '请输入 1-65535 之间的端口';
                  return null;
                },
              ),
            ] else ...[
              Text(
                '本机 Redis 由「软件商店」安装系统软件 redis 后自动接入;手动安装可填写端口后接入。',
                style: TextStyle(
                    fontSize: 12.5, height: 1.4, color: context.panel.textMuted),
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: _port,
                style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(hintText: '端口(留空默认 6379)'),
                validator: (v) {
                  final s = v?.trim() ?? '';
                  if (s.isEmpty) return null; // 留空 = 服务端落默认 6379
                  final p = int.tryParse(s);
                  if (p == null || p < 1 || p > 65535) return '请输入 1-65535 之间的端口';
                  return null;
                },
              ),
            ],
            const SizedBox(height: 12),
            TextFormField(
              controller: _password,
              obscureText: true,
              style: const TextStyle(fontSize: 14),
              decoration: InputDecoration(
                hintText:
                    _editing ? '新密码(留空保留旧密码)' : 'Redis 密码(无密码实例可留空)',
              ),
            ),
            if (_editing) ...[
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('清空密码', style: TextStyle(fontSize: 14)),
                subtitle: Text(
                  '密码留空 + 开启 = 置空密码;留空 + 关闭 = 保留旧密码;填写新密码时以新密码为准',
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                ),
                value: _clearPassword,
                onChanged: (v) => setState(() => _clearPassword = v),
              ),
            ],
            const SizedBox(height: 12),
            TextFormField(
              controller: _remark,
              style: const TextStyle(fontSize: 14),
              decoration: const InputDecoration(hintText: '备注(可选)'),
            ),
            if (_editing) ...[
              const SizedBox(height: 12),
              OutlinedButton.icon(
                onPressed: _testing ? null : _test,
                icon: _testing
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Icons.network_check, size: 18),
                label: const Text('测试连接'),
              ),
              if (_testMessage != null) ...[
                const SizedBox(height: 8),
                Text(
                  _testMessage!,
                  style: TextStyle(
                      fontSize: 13,
                      color: _testOk ? context.panel.success : context.panel.error),
                ),
              ],
            ],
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
