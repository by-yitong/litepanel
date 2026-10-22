import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 容器共享管理底部弹层(docs/api/shares.md,resourceType=container,resourceKey=容器短 ID):
/// 授权列表 / 新建·更新(upsert)/ 撤销。仅资源归属人或 admin 可管理(入口已拦截)。
class ContainerShareSheet extends ConsumerStatefulWidget {
  const ContainerShareSheet({
    super.key,
    required this.containerId,
    required this.containerName,
  });

  final String containerId;
  final String containerName;

  static Future<void> show(
    BuildContext context, {
    required String containerId,
    required String containerName,
  }) {
    return showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (_) => ContainerShareSheet(
        containerId: containerId,
        containerName: containerName,
      ),
    );
  }

  @override
  ConsumerState<ContainerShareSheet> createState() =>
      _ContainerShareSheetState();
}

class _ContainerShareSheetState extends ConsumerState<ContainerShareSheet> {
  final _formKey = GlobalKey<FormState>();
  final _usernameCtrl = TextEditingController();

  List<Map<String, dynamic>> _shares = const [];
  bool _loadingShares = true;
  String? _sharesError;

  String _targetType = 'user';
  final Set<String> _perms = {'view'}; // view 恒有,不可取消
  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _reload();
  }

  @override
  void dispose() {
    _usernameCtrl.dispose();
    super.dispose();
  }

  Future<void> _reload() async {
    setState(() {
      _loadingShares = true;
      _sharesError = null;
    });
    try {
      final list = await ref.read(apiClientProvider).get<List<dynamic>>(
            '/shares',
            query: {
              'resourceType': 'container',
              'resourceKey': widget.containerId,
            },
          );
      if (!mounted) return;
      setState(() {
        _shares = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loadingShares = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loadingShares = false;
        _sharesError = e is ApiError ? e.message : e.toString();
      });
    }
  }

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _save() async {
    if (!(_formKey.currentState?.validate() ?? false)) return;
    setState(() {
      _saving = true;
      _error = null;
    });
    final perms = <String>[
      'view',
      if (_perms.contains('manage')) 'manage',
      if (_perms.contains('delete')) 'delete',
    ];
    final body = <String, dynamic>{
      'resourceType': 'container',
      'resourceKey': widget.containerId,
      'targetType': _targetType,
      'perms': perms,
    };
    if (_targetType == 'user') {
      body['targetUsername'] = _usernameCtrl.text.trim();
    }
    try {
      await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('/shares', body: body);
      if (!mounted) return;
      _toast('授权已保存');
      _usernameCtrl.clear();
      setState(() {
        _perms
          ..clear()
          ..add('view');
        _saving = false;
      });
      _reload();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = e is ApiError ? e.message : e.toString();
      });
    }
  }

  Future<void> _revoke(Map<String, dynamic> share) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '确定撤销对「${_targetLabel(share)}」的授权?',
      danger: true,
      confirmLabel: '撤销',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete('/shares/${share['id']}');
      if (!mounted) return;
      _toast('授权已撤销');
      _reload();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  String _targetLabel(Map<String, dynamic> share) {
    if (share['targetType'] == 'all') return '所有人';
    final name = (share['targetUsername'] ?? '').toString();
    return name.isEmpty ? '指定用户' : name;
  }

  List<String> _sharePerms(Map<String, dynamic> share) {
    final raw = share['perms'];
    if (raw is List) {
      return raw.map((e) => e.toString()).toList();
    }
    return (raw ?? '').toString().split(',').where((s) => s.isNotEmpty).toList();
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              '共享管理 · ${widget.containerName}',
              textAlign: TextAlign.center,
              style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
            ),
            const SizedBox(height: 12),
            Flexible(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 280),
                child: _shareList(),
              ),
            ),
            const SizedBox(height: 12),
            Form(
              key: _formKey,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('新建 / 更新授权',
                      style: TextStyle(
                          fontSize: 13,
                          fontWeight: FontWeight.w600,
                          color: context.panel.textPrimary)),
                  const SizedBox(height: 10),
                  SegmentedButton<String>(
                    segments: const [
                      ButtonSegment(value: 'user', label: Text('指定用户')),
                      ButtonSegment(value: 'all', label: Text('所有人')),
                    ],
                    selected: {_targetType},
                    onSelectionChanged: (s) =>
                        setState(() => _targetType = s.first),
                  ),
                  if (_targetType == 'user') ...[
                    const SizedBox(height: 10),
                    TextFormField(
                      controller: _usernameCtrl,
                      decoration: const InputDecoration(hintText: '目标用户名'),
                      validator: (v) => _targetType == 'user' &&
                              (v == null || v.trim().isEmpty)
                          ? '请输入目标用户名'
                          : null,
                    ),
                  ],
                  const SizedBox(height: 10),
                  Wrap(
                    spacing: 8,
                    children: [
                      FilterChip(
                        label: const Text('查看'),
                        selected: true,
                        onSelected: null, // view 恒有
                      ),
                      FilterChip(
                        label: const Text('管理'),
                        selected: _perms.contains('manage'),
                        onSelected: (v) => setState(() => v
                            ? _perms.add('manage')
                            : _perms.remove('manage')),
                      ),
                      FilterChip(
                        label: const Text('删除'),
                        selected: _perms.contains('delete'),
                        onSelected: (v) => setState(() => v
                            ? _perms.add('delete')
                            : _perms.remove('delete')),
                      ),
                    ],
                  ),
                  if (_error != null) ...[
                    const SizedBox(height: 8),
                    Text(_error!,
                        style: TextStyle(
                            fontSize: 13, color: context.panel.error)),
                  ],
                  const SizedBox(height: 12),
                  FilledButton(
                    onPressed: _saving ? null : _save,
                    child: _saving
                        ? const SizedBox(
                            width: 20,
                            height: 20,
                            child: CircularProgressIndicator(
                                strokeWidth: 2, color: Colors.white),
                          )
                        : const Text('保存授权'),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _shareList() {
    if (_loadingShares && _shares.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_sharesError != null && _shares.isEmpty) {
      return ErrorRetry(message: _sharesError!, onRetry: _reload);
    }
    if (_shares.isEmpty) {
      return Center(
        child: Text('暂无授权',
            style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
      );
    }
    return ListView.separated(
      shrinkWrap: true,
      itemCount: _shares.length,
      separatorBuilder: (_, _) => const Divider(),
      itemBuilder: (_, i) {
        final s = _shares[i];
        return Row(
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(_targetLabel(s),
                      style: const TextStyle(
                          fontSize: 14, fontWeight: FontWeight.w600),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis),
                  const SizedBox(height: 4),
                  Wrap(
                    spacing: 6,
                    runSpacing: 4,
                    children: [
                      for (final p in _sharePerms(s)) _permChip(p),
                    ],
                  ),
                ],
              ),
            ),
            IconButton(
              tooltip: '撤销授权',
              icon: const Icon(Icons.delete_outline, size: 20),
              color: context.panel.error,
              onPressed: () => _revoke(s),
            ),
          ],
        );
      },
    );
  }

  Widget _permChip(String perm) {
    const labels = {'view': '查看', 'manage': '管理', 'delete': '删除'};
    final color = perm == 'delete'
        ? context.panel.error
        : perm == 'manage'
            ? context.panel.primary
            : context.panel.stopped;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(labels[perm] ?? perm,
          style: TextStyle(fontSize: 11, height: 1.3, color: color)),
    );
  }
}
