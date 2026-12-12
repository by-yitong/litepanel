import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 仓库地址校验:必填、不带 scheme 前缀、匹配 host[:port] 字符集。
/// 合法返回 null,否则返回提示(纯函数,供表单与单测共用)。
String? validateRegistryUrl(String raw) {
  final s = raw.trim();
  if (s.isEmpty) return '请输入仓库地址';
  final lower = s.toLowerCase();
  if (lower.startsWith('http://') || lower.startsWith('https://')) {
    return '地址无需包含 http(s):// 前缀';
  }
  if (!RegExp(r'^[a-zA-Z0-9][a-zA-Z0-9.:-]{2,190}$').hasMatch(s)) {
    return '非法仓库地址';
  }
  return null;
}

/// 镜像仓库(全屏):仓库列表(名称/地址/账号/认证 chip),点卡弹删除;
/// AppBar 添加入口 → FormSheet(名称/地址/启用认证开关/账号密码),
/// 登录失败等 400 在弹层内就地展示(FormSheet 异常不关页)。
class DockerRegistriesPage extends ConsumerStatefulWidget {
  const DockerRegistriesPage({super.key});

  @override
  ConsumerState<DockerRegistriesPage> createState() =>
      _DockerRegistriesPageState();
}

class _DockerRegistriesPageState extends ConsumerState<DockerRegistriesPage> {
  List<Map<String, dynamic>> _registries = const [];
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _fetch();
  }

  Future<void> _fetch({bool silent = false}) async {
    if (!silent) {
      setState(() {
        _loading = true;
        _error = null;
      });
    }
    try {
      final list = await ref
          .read(apiClientProvider)
          .get<List<dynamic>>('/docker/registries');
      if (!mounted) return;
      setState(() {
        _registries = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _registries.isNotEmpty) {
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _refresh() => _fetch(silent: _registries.isNotEmpty);

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _showCreate() async {
    final fieldsKey = GlobalKey<_RegistryFieldsState>();
    await FormSheet.show(
      context,
      title: '添加仓库',
      submitLabel: '添加',
      children: [_RegistryFields(key: fieldsKey)],
      onSubmit: () async {
        final body = fieldsKey.currentState?.collect();
        if (body == null) return; // 理论不可达(Form validate 先行)
        await ref.read(apiClientProvider).post<Map<String, dynamic>>(
              '/docker/registries',
              body: body,
            );
        if (!mounted) return;
        _toast('仓库已添加');
      },
    );
    await _refresh();
  }

  Future<void> _showActions(Map<String, dynamic> r) async {
    final name = (r['name'] ?? '').toString();
    final id = (r['id'] as num?)?.toInt() ?? 0;
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (_) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(name,
                  style: const TextStyle(
                      fontSize: 15, fontWeight: FontWeight.w600),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
            ),
            ListTile(
              leading: Icon(Icons.delete_outline, color: context.panel.error),
              title: Text('删除仓库',
                  style: TextStyle(
                      color: context.panel.error, fontSize: 15)),
              onTap: () => Navigator.of(context).pop('remove'),
            ),
            const SizedBox(height: 8),
          ],
        ),
      ),
    );
    if (action != 'remove' || !mounted) return;

    final ok = await ConfirmSheet.show(
      context,
      title: '确定删除仓库「$name」?',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete<Map<String, dynamic>>('/docker/registries/$id');
      if (!mounted) return;
      _toast('仓库已删除');
      await _refresh();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('镜像仓库'),
        actions: [
          IconButton(
            tooltip: '添加仓库',
            icon: const Icon(Icons.add, size: 24),
            onPressed: _showCreate,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _registries.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final Widget placeholder;
    if (_error != null) {
      placeholder = ErrorRetry(message: _error!, onRetry: _refresh);
    } else if (_registries.isEmpty) {
      placeholder = const EmptyState(text: '暂无镜像仓库');
    } else {
      placeholder = const SizedBox.shrink();
    }

    return RefreshIndicator(
      onRefresh: _refresh,
      child: _registries.isEmpty
          ? ListView(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
              children: [
                Padding(
                    padding: const EdgeInsets.only(top: 140),
                    child: placeholder),
              ],
            )
          : ListView.separated(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
              itemCount: _registries.length,
              separatorBuilder: (_, _) => const SizedBox(height: 10),
              itemBuilder: (_, i) => _registryCard(_registries[i]),
            ),
    );
  }

  Widget _registryCard(Map<String, dynamic> r) {
    final name = (r['name'] ?? '').toString();
    final url = (r['url'] ?? '').toString();
    final username = (r['username'] ?? '').toString();
    final auth = r['auth'] == true;

    return PanelCard(
      onTap: () => _showActions(r),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(name,
                    style: Theme.of(context).textTheme.titleMedium,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis),
              ),
              if (auth) ...[
                const SizedBox(width: 8),
                _authChip(),
              ],
            ],
          ),
          const SizedBox(height: 6),
          Text(url,
              style: monoStyle(fontSize: 12.5, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          if (username.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(username,
                style:
                    TextStyle(fontSize: 12, color: context.panel.textMuted),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
          ],
        ],
      ),
    );
  }

  Widget _authChip() {
    final color = context.panel.primary;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text('已认证',
          style: TextStyle(fontSize: 12, height: 1.3, color: color)),
    );
  }
}

/// 添加仓库表单字段(名称/地址/认证开关/账号密码):自持开关状态,
/// 经 GlobalKey 暴露 collect() 供 FormSheet 提交;校验走 Form validator。
class _RegistryFields extends StatefulWidget {
  const _RegistryFields({super.key});

  @override
  State<_RegistryFields> createState() => _RegistryFieldsState();
}

class _RegistryFieldsState extends State<_RegistryFields> {
  final _nameCtrl = TextEditingController();
  final _urlCtrl = TextEditingController();
  final _userCtrl = TextEditingController();
  final _passCtrl = TextEditingController();
  bool _auth = false;

  @override
  void dispose() {
    _nameCtrl.dispose();
    _urlCtrl.dispose();
    _userCtrl.dispose();
    _passCtrl.dispose();
    super.dispose();
  }

  /// 收集请求体(Form validate 通过后调用)。
  Map<String, dynamic> collect() {
    final body = <String, dynamic>{
      'name': _nameCtrl.text.trim(),
      'url': _urlCtrl.text.trim(),
      'auth': _auth,
    };
    if (_auth) {
      body['username'] = _userCtrl.text.trim();
      body['password'] = _passCtrl.text;
    }
    return body;
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        TextFormField(
          controller: _nameCtrl,
          decoration: const InputDecoration(labelText: '名称'),
          validator: (v) =>
              (v ?? '').trim().isEmpty ? '请输入名称' : null,
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: _urlCtrl,
          decoration: const InputDecoration(
            labelText: '地址',
            hintText: '如 registry.cn-hangzhou.aliyuncs.com',
          ),
          validator: (v) => validateRegistryUrl(v ?? ''),
        ),
        const SizedBox(height: 12),
        SwitchListTile(
          contentPadding: EdgeInsets.zero,
          value: _auth,
          onChanged: (v) => setState(() => _auth = v),
          title: const Text('启用认证', style: TextStyle(fontSize: 14)),
          subtitle: const Text('私有仓库需登录(用户名与密码必填)',
              style: TextStyle(fontSize: 11.5)),
        ),
        if (_auth) ...[
          const SizedBox(height: 12),
          TextFormField(
            controller: _userCtrl,
            decoration: const InputDecoration(labelText: '用户名'),
            validator: (v) => (_auth && (v ?? '').trim().isEmpty)
                ? '启用认证时用户名必填'
                : null,
          ),
          const SizedBox(height: 12),
          TextFormField(
            controller: _passCtrl,
            obscureText: true,
            decoration: const InputDecoration(labelText: '密码'),
            validator: (v) =>
                (_auth && (v ?? '').isEmpty) ? '启用认证时密码必填' : null,
          ),
        ],
      ],
    );
  }
}
