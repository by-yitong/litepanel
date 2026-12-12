import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'trash_models.dart';

/// 回收站页:文件 / 数据库 两个分段(切换 chip 与数据库页同款)。
/// 行内操作:恢复、彻底删除;顶部「清空」(二次确认);下拉刷新,操作后自动刷新。
/// 保留期(GET /trash/config → retainDays)只读展示,设置入口仅 Web 端。
class TrashPage extends ConsumerStatefulWidget {
  const TrashPage({super.key});

  @override
  ConsumerState<TrashPage> createState() => _TrashPageState();
}

class _TrashPageState extends ConsumerState<TrashPage> {
  bool _databases = false; // 当前分段:false=文件,true=数据库

  List<TrashFileItem>? _files;
  List<TrashDbItem>? _dbs;
  bool _loading = true;
  String? _error;
  int? _retainDays;

  ApiClient get _api => ref.read(apiClientProvider);

  @override
  void initState() {
    super.initState();
    _load();
    _loadConfig();
  }

  void _snack(String msg, {bool error = false}) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(msg, style: TextStyle(color: error ? context.panel.error : null)),
        ),
      );
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      if (_databases) {
        final d = await _api.get<Map<String, dynamic>>('/trash/databases');
        final items = ((d['items'] as List?) ?? const [])
            .map((e) => TrashDbItem.fromMap((e as Map).cast<String, dynamic>()))
            .toList();
        if (!mounted) return;
        setState(() {
          _dbs = items;
          _loading = false;
        });
      } else {
        final d = await _api.get<Map<String, dynamic>>('/trash/files');
        final items = ((d['items'] as List?) ?? const [])
            .map((e) => TrashFileItem.fromMap((e as Map).cast<String, dynamic>()))
            .toList();
        if (!mounted) return;
        setState(() {
          _files = items;
          _loading = false;
        });
      }
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : '加载失败';
      });
    }
  }

  /// 保留期配置:读取失败仅隐藏提示行,不影响列表。
  Future<void> _loadConfig() async {
    try {
      final d = await _api.get<Map<String, dynamic>>('/trash/config');
      if (!mounted) return;
      setState(() => _retainDays = (d['retainDays'] as num?)?.toInt());
    } catch (_) {
      // 忽略:保留期提示非关键信息
    }
  }

  // ------------------------------------------------------------- 操作

  Future<void> _restoreFile(TrashFileItem item) async {
    try {
      final res =
          await _api.post<Map<String, dynamic>>('/trash/files/${item.id}/restore');
      if (!mounted) return;
      final path = res['path'] as String?;
      _snack(path == null || path.isEmpty ? '已恢复' : '已恢复到 $path');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : '恢复失败', error: true);
    }
  }

  Future<void> _restoreDb(TrashDbItem item) async {
    try {
      await _api.post<Map<String, dynamic>>('/trash/databases/${item.id}/restore');
      if (!mounted) return;
      _snack('「${item.name}」已恢复');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : '恢复失败', error: true);
    }
  }

  Future<void> _purgeFile(TrashFileItem item) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '彻底删除「${item.name}」?\n此操作不可恢复。',
      danger: true,
      confirmLabel: '彻底删除',
    );
    if (!ok || !mounted) return;
    try {
      await _api.delete<dynamic>('/trash/files/${item.id}');
      if (!mounted) return;
      _snack('已彻底删除');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : '操作失败', error: true);
    }
  }

  Future<void> _purgeDb(TrashDbItem item) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '彻底删除「${item.name}」?\n此操作不可恢复。',
      danger: true,
      confirmLabel: '彻底删除',
    );
    if (!ok || !mounted) return;
    try {
      await _api.delete<dynamic>('/trash/databases/${item.id}');
      if (!mounted) return;
      _snack('已彻底删除');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : '操作失败', error: true);
    }
  }

  /// 清空当前分类(二次确认)。
  Future<void> _clearAll() async {
    final count = _databases ? (_dbs?.length ?? 0) : (_files?.length ?? 0);
    if (count == 0) return;
    final ok = await ConfirmSheet.show(
      context,
      title: _databases
          ? '清空数据库回收站?共 $count 项\n全部彻底删除,不可恢复。'
          : '清空文件回收站?共 $count 项\n全部彻底删除,不可恢复。',
      danger: true,
      confirmLabel: '清空',
    );
    if (!ok || !mounted) return;
    try {
      await _api.delete<dynamic>(_databases ? '/trash/databases' : '/trash/files');
      if (!mounted) return;
      _snack('回收站已清空');
      _load();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : '操作失败', error: true);
    }
  }

  // ------------------------------------------------------------- UI

  @override
  Widget build(BuildContext context) {
    final hasItems = _databases ? (_dbs?.isNotEmpty ?? false) : (_files?.isNotEmpty ?? false);
    return Scaffold(
      appBar: AppBar(
        title: const Text('回收站'),
        actions: [
          IconButton(
            tooltip: _databases ? '清空数据库回收站' : '清空文件回收站',
            icon: Icon(
              Icons.delete_sweep_outlined,
              color: hasItems ? context.panel.error : context.panel.textMuted,
            ),
            onPressed: hasItems ? _clearAll : null,
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _segmentSwitcher(),
          if (_retainDays != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
              child: Text(
                '条目保留 $_retainDays 天,到期自动彻底删除;保留期可在 Web 端调整',
                style: TextStyle(fontSize: 12, color: context.panel.textMuted),
              ),
            ),
          Expanded(child: _body()),
        ],
      ),
    );
  }

  /// 分段切换 chip(样式与数据库页引擎切换一致)。
  Widget _segmentSwitcher() {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 10, 16, 4),
      child: Row(
        children: [
          Expanded(child: _segmentChip(false, '文件')),
          const SizedBox(width: 8),
          Expanded(child: _segmentChip(true, '数据库')),
        ],
      ),
    );
  }

  Widget _segmentChip(bool databases, String label) {
    final selected = _databases == databases;
    return InkWell(
      onTap: () {
        if (_databases == databases) return;
        setState(() => _databases = databases);
        _load();
      },
      borderRadius: BorderRadius.circular(999),
      child: Container(
        padding: const EdgeInsets.symmetric(vertical: 8),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          color: selected ? context.panel.primary.withValues(alpha: 0.16) : Colors.transparent,
          borderRadius: BorderRadius.circular(999),
          border: Border.all(
            color: selected ? context.panel.primary.withValues(alpha: 0.55) : context.panel.cardBorder,
          ),
        ),
        child: Text(
          label,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(
            fontSize: 12,
            height: 1.2,
            fontWeight: selected ? FontWeight.w600 : FontWeight.w400,
            color: selected ? context.panel.primary : context.panel.textMuted,
          ),
        ),
      ),
    );
  }

  Widget _body() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_error != null) {
      return ErrorRetry(message: _error!, onRetry: _load);
    }
    if (_databases) {
      final dbs = _dbs ?? const <TrashDbItem>[];
      if (dbs.isEmpty) return _empty('数据库回收站为空');
      return RefreshIndicator(
        onRefresh: _load,
        child: ListView.separated(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
          itemCount: dbs.length,
          separatorBuilder: (_, _) => const SizedBox(height: 10),
          itemBuilder: (_, i) => _dbCard(dbs[i]),
        ),
      );
    }
    final files = _files ?? const <TrashFileItem>[];
    if (files.isEmpty) return _empty('文件回收站为空');
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView.separated(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        itemCount: files.length,
        separatorBuilder: (_, _) => const SizedBox(height: 10),
        itemBuilder: (_, i) => _fileCard(files[i]),
      ),
    );
  }

  Widget _empty(String text) {
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 24),
        children: [
          Padding(
            padding: const EdgeInsets.only(top: 60),
            child: EmptyState(text: text),
          ),
        ],
      ),
    );
  }

  Widget _fileCard(TrashFileItem item) {
    return PanelCard(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            width: 38,
            height: 38,
            decoration: BoxDecoration(
              color: context.panel.inputFill,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: context.panel.cardBorder),
            ),
            child: Icon(
              item.isDir ? Icons.folder_outlined : Icons.description_outlined,
              color: context.panel.primary,
              size: 20,
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  item.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w500),
                ),
                if (item.origPathView.isNotEmpty) ...[
                  const SizedBox(height: 3),
                  Text(
                    '原路径:${item.origPathView}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: monoStyle(fontSize: 12, color: context.panel.textMuted),
                  ),
                ],
                const SizedBox(height: 3),
                Text(
                  '${item.sizeLabel} · 删除 ${item.deletedLabel} · ${item.expiresLabel} 到期',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                ),
                if (item.ownerUsername.isNotEmpty)
                  Text(
                    '删除人:${item.ownerUsername}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                  ),
              ],
            ),
          ),
          IconButton(
            tooltip: '恢复',
            icon: Icon(Icons.restore_outlined, size: 20, color: context.panel.primary),
            onPressed: () => _restoreFile(item),
          ),
          IconButton(
            tooltip: '彻底删除',
            icon: Icon(Icons.delete_forever_outlined,
                size: 20, color: context.panel.textMuted),
            onPressed: () => _purgeFile(item),
          ),
        ],
      ),
    );
  }

  Widget _dbCard(TrashDbItem item) {
    return PanelCard(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        item.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: monoStyle(
                            fontSize: 14,
                            weight: FontWeight.w600,
                            color: context.panel.textPrimary),
                      ),
                    ),
                    const SizedBox(width: 8),
                    _engineChip(item),
                  ],
                ),
                if (item.serverName.isNotEmpty) ...[
                  const SizedBox(height: 4),
                  Text(
                    '服务器:${item.serverName}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                  ),
                ],
                const SizedBox(height: 3),
                Text(
                  '${item.sizeLabel} · 删除 ${item.deletedLabel} · ${item.expiresLabel} 到期',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                ),
                if (item.ownerUsername.isNotEmpty)
                  Text(
                    '删除人:${item.ownerUsername}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12, color: context.panel.textMuted),
                  ),
              ],
            ),
          ),
          IconButton(
            tooltip: '恢复',
            icon: Icon(Icons.restore_outlined, size: 20, color: context.panel.primary),
            onPressed: () => _restoreDb(item),
          ),
          IconButton(
            tooltip: '彻底删除',
            icon: Icon(Icons.delete_forever_outlined,
                size: 20, color: context.panel.textMuted),
            onPressed: () => _purgeDb(item),
          ),
        ],
      ),
    );
  }

  /// 引擎徽标(主色小 chip,与库管理页 kind chip 同构)。
  Widget _engineChip(TrashDbItem item) {
    final color = context.panel.primary;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        item.engineLabel,
        style: TextStyle(fontSize: 12, height: 1.3, color: color),
      ),
    );
  }
}
