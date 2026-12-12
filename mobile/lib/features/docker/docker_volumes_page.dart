import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'docker_networks_page.dart';

/// 存储卷管理(全屏):卷列表(name/driver),点卡弹删除确认;
/// AppBar 新建入口 → FormSheet(名称必填)。
class DockerVolumesPage extends ConsumerStatefulWidget {
  const DockerVolumesPage({super.key});

  @override
  ConsumerState<DockerVolumesPage> createState() => _DockerVolumesPageState();
}

class _DockerVolumesPageState extends ConsumerState<DockerVolumesPage> {
  List<Map<String, dynamic>> _volumes = const [];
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
          await ref.read(apiClientProvider).get<List<dynamic>>('/docker/volumes');
      if (!mounted) return;
      setState(() {
        _volumes = list
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _volumes.isNotEmpty) {
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _refresh() => _fetch(silent: _volumes.isNotEmpty);

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  Future<void> _showCreate() async {
    final nameCtrl = TextEditingController();
    await FormSheet.show(
      context,
      title: '新建存储卷',
      submitLabel: '创建',
      children: [
        TextFormField(
          controller: nameCtrl,
          decoration: const InputDecoration(
            labelText: '名称',
            hintText: '如 app-data',
          ),
          validator: (v) =>
              kDockerNameRegExp.hasMatch((v ?? '').trim()) ? null : '名称不合法',
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).post<Map<String, dynamic>>(
              '/docker/volumes',
              body: {'name': nameCtrl.text.trim()},
            );
        if (!mounted) return;
        _toast('存储卷已创建');
      },
    );
    nameCtrl.dispose();
    await _refresh();
  }

  Future<void> _showActions(Map<String, dynamic> v) async {
    final name = (v['name'] ?? '').toString();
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
              title: Text('删除存储卷',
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
      title: '确定删除存储卷「$name」?',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref
          .read(apiClientProvider)
          .delete<Map<String, dynamic>>('/docker/volumes/$name');
      if (!mounted) return;
      _toast('存储卷已删除');
      await _refresh();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('存储卷管理'),
        actions: [
          IconButton(
            tooltip: '新建存储卷',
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
    if (_loading && _volumes.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final Widget placeholder;
    if (_error != null) {
      placeholder = ErrorRetry(message: _error!, onRetry: _refresh);
    } else if (_volumes.isEmpty) {
      placeholder = const EmptyState(text: '暂无存储卷');
    } else {
      placeholder = const SizedBox.shrink();
    }

    return RefreshIndicator(
      onRefresh: _refresh,
      child: _volumes.isEmpty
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
              itemCount: _volumes.length,
              separatorBuilder: (_, _) => const SizedBox(height: 10),
              itemBuilder: (_, i) => _volumeCard(_volumes[i]),
            ),
    );
  }

  Widget _volumeCard(Map<String, dynamic> v) {
    final name = (v['name'] ?? '').toString();
    final driver = (v['driver'] ?? '').toString();

    return PanelCard(
      onTap: () => _showActions(v),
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
          Text(driver.isEmpty ? '--' : driver,
              style: monoStyle(fontSize: 12, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
        ],
      ),
    );
  }
}
