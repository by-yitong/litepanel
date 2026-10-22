import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/widgets/widgets.dart';
import 'db_redis_models.dart';

/// Redis Key 详情:值预览(可复制)、TTL 修改(正整数秒 / 设为永久)、
/// string 在线改值、删除 key(ConfirmSheet danger)。
/// TTL/改值成功后就地刷新;删除成功返回上一页(列表由详情页刷新)。
class RedisKeyDetailPage extends ConsumerStatefulWidget {
  const RedisKeyDetailPage({super.key, required this.server, required this.keyName});

  final RedisServer server;
  final String keyName;

  @override
  ConsumerState<RedisKeyDetailPage> createState() => _RedisKeyDetailPageState();
}

class _RedisKeyDetailPageState extends ConsumerState<RedisKeyDetailPage> {
  RedisKeyDetail? _detail;
  bool _loading = true;
  String? _error;

  @override
  void initState() {
    super.initState();
    _loadKey();
  }

  Future<void> _loadKey() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final d = await ref.read(apiClientProvider).get<Map<String, dynamic>>(
        '/db/redis/servers/${widget.server.id}/key',
        query: {'name': widget.keyName},
      );
      if (!mounted) return;
      setState(() {
        _detail = RedisKeyDetail.fromMap(d);
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _error = e is ApiError ? e.message : e.toString(); // 404 key 不存在原文
      });
    }
  }

  void _snack(String msg, {bool error = false}) {
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(
        content: Text(msg, style: TextStyle(color: error ? context.panel.error : null)),
      ));
  }

  /// 修改 TTL:PUT key {ttlSeconds}(正整数 = EXPIRE 秒)。
  Future<void> _editTtl() async {
    final detail = _detail;
    if (detail == null) return;
    final ctrl = TextEditingController();
    var changed = false;
    await FormSheet.show(
      context,
      title: '修改 TTL · ${widget.keyName}',
      submitLabel: '设置过期',
      children: [
        Text(
          '当前 TTL:${redisTtlLabel(detail.ttlSeconds)};正整数 = N 秒后过期,0 非法。',
          style: TextStyle(fontSize: 12.5, color: context.panel.textMuted),
        ),
        const SizedBox(height: 12),
        TextFormField(
          controller: ctrl,
          keyboardType: TextInputType.number,
          style: monoStyle(color: context.panel.textPrimary, fontSize: 13.5),
          decoration: const InputDecoration(hintText: '过期秒数'),
          validator: (v) {
            final n = int.tryParse(v?.trim() ?? '');
            if (n == null || n <= 0) return '请输入正整数秒数';
            return null;
          },
        ),
        const SizedBox(height: 8),
        Builder(
          builder: (sheetCtx) => Align(
            alignment: Alignment.centerRight,
            child: TextButton.icon(
              onPressed: () => _persistForever(sheetCtx),
              icon: const Icon(Icons.all_inclusive, size: 16),
              label: const Text('设为永久'),
            ),
          ),
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).put<dynamic>(
          '/db/redis/servers/${widget.server.id}/key',
          body: {'name': widget.keyName, 'ttlSeconds': int.parse(ctrl.text.trim())},
        );
        changed = true;
      },
    );
    if (!changed || !mounted) return;
    _snack('TTL 已更新');
    _loadKey();
  }

  /// 设为永久:PUT key {ttlSeconds: -1}(PERSIST)。
  Future<void> _persistForever(BuildContext sheetCtx) async {
    try {
      await ref.read(apiClientProvider).put<dynamic>(
        '/db/redis/servers/${widget.server.id}/key',
        body: {'name': widget.keyName, 'ttlSeconds': -1},
      );
      if (!sheetCtx.mounted) return;
      Navigator.of(sheetCtx).pop(); // 关闭弹层(FormSheet)
      if (!mounted) return;
      _snack('已设为永久');
      _loadKey();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  /// 在线改值(仅 string):PUT key/value {name, value}。
  Future<void> _editValue() async {
    final ctrl = TextEditingController();
    var changed = false;
    await FormSheet.show(
      context,
      title: '修改值 · ${widget.keyName}',
      submitLabel: '保存',
      children: [
        TextFormField(
          controller: ctrl,
          style: monoStyle(color: context.panel.textPrimary, fontSize: 13),
          minLines: 4,
          maxLines: 8,
          decoration: const InputDecoration(hintText: '输入新值(最长 65536 字节,可含换行)'),
          validator: (v) => (v == null || v.isEmpty) ? '请输入新值' : null,
        ),
      ],
      onSubmit: () async {
        await ref.read(apiClientProvider).put<dynamic>(
          '/db/redis/servers/${widget.server.id}/key/value',
          body: {'name': widget.keyName, 'value': ctrl.text},
        );
        changed = true;
      },
    );
    if (!changed || !mounted) return;
    _snack('值已更新');
    _loadKey();
  }

  /// 删除 key:DELETE key?name=(幂等);成功后返回上一页。
  Future<void> _deleteKey() async {
    final ok = await ConfirmSheet.show(
      context,
      title: '删除 Key「${widget.keyName}」?\n该操作不可恢复。',
      danger: true,
      confirmLabel: '删除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete<dynamic>(
        '/db/redis/servers/${widget.server.id}/key',
        query: {'name': widget.keyName},
      );
      if (!mounted) return;
      _snack('Key 已删除');
      Navigator.of(context).pop();
    } catch (e) {
      if (!mounted) return;
      _snack(e is ApiError ? e.message : e.toString(), error: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    final detail = _detail;
    return Scaffold(
      appBar: AppBar(
        title: Text(widget.keyName, maxLines: 1, overflow: TextOverflow.ellipsis),
      ),
      body: _loading && detail == null
          ? const Center(child: CircularProgressIndicator(strokeWidth: 2))
          : _error != null && detail == null
              ? ErrorRetry(message: _error!, onRetry: _loadKey)
              : ListView(
                  padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
                  children: [
                    _infoCard(detail!),
                    const SizedBox(height: 12),
                    _valueCard(detail),
                    const SizedBox(height: 16),
                    if (detail.type == 'string') ...[
                      OutlinedButton.icon(
                        onPressed: _editValue,
                        icon: const Icon(Icons.edit_outlined, size: 18),
                        label: const Text('修改值'),
                      ),
                      const SizedBox(height: 10),
                    ],
                    FilledButton.icon(
                      style: FilledButton.styleFrom(backgroundColor: context.panel.error),
                      onPressed: _deleteKey,
                      icon: const Icon(Icons.delete_outline, size: 18),
                      label: const Text('删除 Key'),
                    ),
                  ],
                ),
    );
  }

  Widget _infoCard(RedisKeyDetail d) {
    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  d.name,
                  style: monoStyle(color: context.panel.textPrimary, fontSize: 14, weight: FontWeight.w600),
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                ),
              ),
              const SizedBox(width: 8),
              _typeChip(d.type),
            ],
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              Text('TTL', style: TextStyle(fontSize: 13, color: context.panel.textMuted)),
              const Spacer(),
              Text(redisTtlLabel(d.ttlSeconds), style: monoStyle(color: context.panel.textPrimary, fontSize: 13)),
              TextButton(onPressed: _editTtl, child: const Text('修改')),
            ],
          ),
        ],
      ),
    );
  }

  Widget _valueCard(RedisKeyDetail d) {
    return PanelCard(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const SectionTitle(icon: Icons.data_object_outlined, title: '值预览'),
          const SizedBox(height: 10),
          SelectableText(
            d.value.isEmpty ? '(空)' : d.value,
            style: monoStyle(color: context.panel.textPrimary, fontSize: 13).copyWith(height: 1.5),
          ),
        ],
      ),
    );
  }

  Widget _typeChip(String type) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
      decoration: BoxDecoration(
        color: context.panel.primary.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(999),
      ),
      child: Text(
        type,
        style: TextStyle(fontSize: 11.5, height: 1.3, color: context.panel.primary),
      ),
    );
  }
}
