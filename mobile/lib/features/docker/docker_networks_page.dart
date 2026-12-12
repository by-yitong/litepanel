import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';

/// 网络/存储卷名称规则(字母/数字开头,后续字母/数字/_/./-,总长 1-64)。
final RegExp kDockerNameRegExp = RegExp(r'^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$');

const List<String> kNetworkDrivers = <String>[
  'bridge', 'overlay', 'macvlan', 'host', 'none',
];

/// Docker 内置网络(不可删除/不可创建)。
const Set<String> kBuiltinNetworks = <String>{'bridge', 'host', 'none'};

/// 网络管理(全屏):网络列表(name/driver/scope),点卡弹删除(内置网络
/// 拦截提示);AppBar 新建入口 → FormSheet(名称 + driver 下拉)。
class DockerNetworksPage extends ConsumerStatefulWidget {
  const DockerNetworksPage({super.key});

  @override
  ConsumerState<DockerNetworksPage> createState() =>
      _DockerNetworksPageState();
}

class _DockerNetworksPageState extends ConsumerState<DockerNetworksPage> {
  List<Map<String, dynamic>> _networks = const [];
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
      final list =
          await ref.read(apiClientProvider).get<List<dynamic>>('/docker/networks');
      if (!mounted) return;
      setState(() {
        _networks = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _networks.isNotEmpty) {
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _refresh() => _fetch(silent: _networks.isNotEmpty);

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _showCreate() async {
    final nameCtrl = TextEditingController();
    var driver = 'bridge';
    await FormSheet.show(
      context,
      title: '新建网络',
      submitLabel: '创建',
      children: [
        TextFormField(
          controller: nameCtrl,
          decoration: const InputDecoration(
            labelText: '名称',
            hintText: '如 app-net',
          ),
          validator: (v) =>
              kDockerNameRegExp.hasMatch((v ?? '').trim()) ? null : '名称不合法',
        ),
        const SizedBox(height: 12),
        DropdownButtonFormField<String>(
          initialValue: driver,
          decoration: const InputDecoration(labelText: '驱动'),
          items: [
            for (final d in kNetworkDrivers)
              DropdownMenuItem<String>(
                value: d,
                child: Text(d, style: const TextStyle(fontSize: 14)),
              ),
          ],
          onChanged: (v) => driver = v ?? 'bridge',
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).post<Map<String, dynamic>>(
              '/docker/networks',
              body: {'name': nameCtrl.text.trim(), 'driver': driver},
            );
        if (!mounted) return;
        _toast('网络已创建');
      },
    );
    nameCtrl.dispose();
    await _refresh();
  }

  Future<void> _showActions(Map<String, dynamic> n) async {
    final name = (n['name'] ?? '').toString();
    if (kBuiltinNetworks.contains(name)) {
      _toast('内置网络不可删除');
      return;
    }
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (_) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(name,
                  style: monoStyle(
                      fontSize: 13.5,
                      weight: FontWeight.w600,
                      color: context.panel.textPrimary),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
            ),
            ListTile(
              leading: Icon(Icons.delete_outline, color: context.panel.error),
              title: Text('删除网络',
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
      title: '确定删除网络「$name」?',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete<Map<String, dynamic>>('/docker/networks/$name');
      if (!mounted) return;
      _toast('网络已删除');
      await _refresh();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('网络管理'),
        actions: [
          IconButton(
            tooltip: '新建网络',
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
    if (_loading && _networks.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final Widget placeholder;
    if (_error != null) {
      placeholder = ErrorRetry(message: _error!, onRetry: _refresh);
    } else if (_networks.isEmpty) {
      placeholder = const EmptyState(text: '暂无网络');
    } else {
      placeholder = const SizedBox.shrink();
    }

    return RefreshIndicator(
      onRefresh: _refresh,
      child: _networks.isEmpty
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
              itemCount: _networks.length,
              separatorBuilder: (_, _) => const SizedBox(height: 10),
              itemBuilder: (_, i) => _networkCard(_networks[i]),
            ),
    );
  }

  Widget _networkCard(Map<String, dynamic> n) {
    final name = (n['name'] ?? '').toString();
    final driver = (n['driver'] ?? '').toString();
    final scope = (n['scope'] ?? '').toString();

    return PanelCard(
      onTap: () => _showActions(n),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(name,
              style: monoStyle(
                  fontSize: 14,
                  weight: FontWeight.w600,
                  color: context.panel.textPrimary),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          const SizedBox(height: 6),
          Text(
            [driver, scope].where((e) => e.isNotEmpty).join(' · '),
            style: monoStyle(fontSize: 12, color: context.panel.textMuted),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ],
      ),
    );
  }
}
