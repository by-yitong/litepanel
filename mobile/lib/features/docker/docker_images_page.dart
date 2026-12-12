import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/navigation.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import '../tasks/task_detail_page.dart';

/// 镜像管理(全屏):镜像列表(repository:tag/id/大小/创建时间),点卡弹
/// 删除确认;AppBar 拉取入口 → FormSheet(镜像引用 + 仓库下拉)提交异步
/// 拉取任务,可跳任务详情。
class DockerImagesPage extends ConsumerStatefulWidget {
  const DockerImagesPage({super.key});

  @override
  ConsumerState<DockerImagesPage> createState() => _DockerImagesPageState();
}

class _DockerImagesPageState extends ConsumerState<DockerImagesPage> {
  List<Map<String, dynamic>> _images = const [];
  bool _installed = true;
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
      final d = await ref
          .read(apiClientProvider)
          .get<Map<String, dynamic>>('/docker/images');
      if (!mounted) return;
      setState(() {
        _installed = d['installed'] == true;
        _images = ((d['images'] as List?) ?? const [])
            .whereType<Map>()
            .map((m) => m.cast<String, dynamic>())
            .toList();
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiError ? e.message : e.toString();
      if (silent && _images.isNotEmpty) {
        _toast('刷新失败:$msg');
        return;
      }
      setState(() {
        _loading = false;
        _error = msg;
      });
    }
  }

  Future<void> _refresh() => _fetch(silent: _images.isNotEmpty);

  void _toast(String msg) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(msg)));
  }

  /// 拉取任务提交后的提示:附「查看」action 跳任务详情。
  void _toastWithTask(String msg, int? taskId) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(msg),
        action: taskId == null
            ? null
            : SnackBarAction(
                label: '查看',
                onPressed: () {
                  if (!mounted) return;
                  pushRoot<void>(
                      context, (_) => TaskDetailPage(taskId: taskId));
                },
              ),
      ));
  }

  Future<void> _showPull() async {
    final imageCtrl = TextEditingController();
    var registryId = 0; // 0 = 默认仓库
    await FormSheet.show(
      context,
      title: '拉取镜像',
      submitLabel: '拉取',
      children: [
        TextFormField(
          controller: imageCtrl,
          style: monoStyle(color: context.panel.textPrimary),
          decoration: const InputDecoration(
            labelText: '镜像引用',
            hintText: '如 nginx:1.27',
          ),
          validator: (v) =>
              (v ?? '').trim().isEmpty ? '请输入镜像引用' : null,
        ),
        const SizedBox(height: 12),
        _RegistryDropdown(onChanged: (v) => registryId = v),
      ],
      onSubmit: () async {
        final body = <String, dynamic>{'image': imageCtrl.text.trim()};
        if (registryId != 0) body['registryId'] = registryId;
        final res = await ref.read(apiClientProvider).post<Map<String, dynamic>>(
              '/docker/images/pull',
              body: body,
            );
        if (!mounted) return;
        _toastWithTask('拉取任务已提交', (res['taskId'] as num?)?.toInt());
      },
    );
    imageCtrl.dispose();
  }

  Future<void> _showActions(Map<String, dynamic> img) async {
    final repo = (img['repository'] ?? '').toString();
    final tag = (img['tag'] ?? '').toString();
    final id = (img['id'] ?? '').toString();
    // 悬空镜像(dangling)repository/tag 为 <none>,用 repository:tag 作 ref 必 400,改用镜像 id
    final refText = repo == '<none>' && id.isNotEmpty ? id : '$repo:$tag';
    final action = await showModalBottomSheet<String>(
      context: context,
      builder: (_) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: Text(refText,
                  style: monoStyle(
                      fontSize: 13.5,
                      weight: FontWeight.w600,
                      color: context.panel.textPrimary),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis),
            ),
            ListTile(
              leading: Icon(Icons.delete_outline, color: context.panel.error),
              title: Text('删除镜像',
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
      title: '确定删除镜像「$refText」?',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete<Map<String, dynamic>>(
            '/docker/images/${Uri.encodeComponent(refText)}',
          );
      if (!mounted) return;
      _toast('镜像已删除');
      await _refresh();
    } catch (e) {
      if (mounted) _toast(e is ApiError ? e.message : e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('镜像管理'),
        actions: [
          IconButton(
            tooltip: '拉取镜像',
            icon: const Icon(Icons.download_outlined, size: 22),
            onPressed: _showPull,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: _buildBody(),
    );
  }

  Widget _buildBody() {
    if (_loading && _images.isEmpty) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }

    final Widget placeholder;
    if (_error != null) {
      placeholder = ErrorRetry(message: _error!, onRetry: _refresh);
    } else if (!_installed) {
      placeholder = const EmptyState(text: '未检测到 Docker');
    } else if (_images.isEmpty) {
      placeholder = const EmptyState(text: '暂无镜像');
    } else {
      placeholder = const SizedBox.shrink();
    }

    return RefreshIndicator(
      onRefresh: _refresh,
      child: _images.isEmpty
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
              itemCount: _images.length,
              separatorBuilder: (_, _) => const SizedBox(height: 10),
              itemBuilder: (_, i) => _imageCard(_images[i]),
            ),
    );
  }

  Widget _imageCard(Map<String, dynamic> img) {
    final repo = (img['repository'] ?? '').toString();
    final tag = (img['tag'] ?? '').toString();
    final id = (img['id'] ?? '').toString();
    final size = (img['size'] ?? '').toString();
    final createdAt = (img['createdAt'] ?? '').toString();

    return PanelCard(
      onTap: () => _showActions(img),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('$repo:$tag',
              style: monoStyle(
                  fontSize: 14,
                  weight: FontWeight.w600,
                  color: context.panel.textPrimary),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          const SizedBox(height: 6),
          Text(id,
              style: monoStyle(fontSize: 12, color: context.panel.textMuted),
              maxLines: 1,
              overflow: TextOverflow.ellipsis),
          const SizedBox(height: 6),
          Text(
            createdAt.isEmpty ? size : '$size · $createdAt',
            style: TextStyle(fontSize: 12, color: context.panel.textMuted),
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
        ],
      ),
    );
  }
}

/// 拉取表单内的仓库下拉:0 = 默认仓库;列表来自 GET /docker/registries,
/// 加载失败静默降级为仅默认仓库(不影响拉取)。
class _RegistryDropdown extends ConsumerStatefulWidget {
  const _RegistryDropdown({required this.onChanged});

  final ValueChanged<int> onChanged;

  @override
  ConsumerState<_RegistryDropdown> createState() => _RegistryDropdownState();
}

class _RegistryDropdownState extends ConsumerState<_RegistryDropdown> {
  List<Map<String, dynamic>> _registries = const [];
  int _value = 0;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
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
      });
    } catch (_) {
      // 降级:仅默认仓库
    }
  }

  @override
  Widget build(BuildContext context) {
    return DropdownButtonFormField<int>(
      initialValue: _value,
      decoration: const InputDecoration(labelText: '仓库'),
      items: [
        const DropdownMenuItem<int>(
          value: 0,
          child: Text('默认仓库', style: TextStyle(fontSize: 14)),
        ),
        for (final r in _registries)
          DropdownMenuItem<int>(
            value: (r['id'] as num?)?.toInt() ?? 0,
            child: Text((r['name'] ?? '').toString(),
                style: const TextStyle(fontSize: 14),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
          ),
      ],
      onChanged: (v) {
        final value = v ?? 0;
        setState(() => _value = value);
        widget.onChanged(value);
      },
    );
  }
}
