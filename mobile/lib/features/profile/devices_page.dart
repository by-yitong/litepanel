import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';
import '../../core/utils/format.dart';
import '../../core/widgets/widgets.dart';

/// 登录设备管理:本人会话列表(GET /auth/sessions),
/// 当前设备只读标「当前」,其余可吊销(DELETE /auth/sessions/:id)。
class DevicesPage extends ConsumerStatefulWidget {
  const DevicesPage({super.key});

  @override
  ConsumerState<DevicesPage> createState() => _DevicesPageState();
}

class _Device {
  _Device._(Map<String, dynamic> d)
      : id = d['id'] as String? ?? '',
        deviceType = d['deviceType'] as String? ?? 'web',
        deviceName = d['deviceName'] as String? ?? '未知设备',
        lastSeenAt = d['lastSeenAt'] as String? ?? '',
        current = d['current'] == true;

  final String id;
  final String deviceType;
  final String deviceName;
  final String lastSeenAt;
  final bool current;
}

class _DevicesPageState extends ConsumerState<DevicesPage> {
  late Future<List<_Device>> _future;

  @override
  void initState() {
    super.initState();
    _future = _load();
  }

  Future<List<_Device>> _load() async {
    final list = await ref.read(apiClientProvider).get<List<dynamic>>('/auth/sessions');
    return [for (final e in list) _Device._((e as Map).cast<String, dynamic>())];
  }

  void _retry() => setState(() => _future = _load());

  Future<void> _revoke(_Device d) async {
    final ok = await ConfirmSheet.show(
      context,
      title: '确定移除「${d.deviceName}」?该设备将退出登录',
      danger: true,
      confirmLabel: '移除',
    );
    if (!ok || !mounted) return;
    try {
      await ref.read(apiClientProvider).delete('/auth/sessions/${d.id}');
      if (!mounted) return;
      setState(() => _future = _load());
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(const SnackBar(content: Text('已移除登录设备')));
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context)
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(
          content: Text(e is ApiError ? e.message : '操作失败'),
        ));
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('登录设备')),
      body: FutureBuilder<List<_Device>>(
        future: _future,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const Center(child: CircularProgressIndicator(strokeWidth: 2));
          }
          if (snap.hasError) {
            return ErrorRetry(message: snap.error.toString(), onRetry: _retry);
          }
          final devices = snap.data ?? const <_Device>[];
          if (devices.isEmpty) return const EmptyState(text: '暂无登录设备');
          return ListView(
            padding: const EdgeInsets.fromLTRB(16, 12, 16, 24),
            children: [
              PanelCard(
                child: Column(
                  children: [
                    for (var i = 0; i < devices.length; i++) ...[
                      if (i > 0) const Divider(height: 1),
                      _row(devices[i]),
                    ],
                  ],
                ),
              ),
            ],
          );
        },
      ),
    );
  }

  Widget _row(_Device d) {
    final isApp = d.deviceType == 'app';
    return ListTile(
      contentPadding: EdgeInsets.zero,
      dense: true,
      leading: Icon(
        isApp ? Icons.smartphone_rounded : Icons.computer_rounded,
        size: 22,
        color: context.panel.textMuted,
      ),
      title: Row(
        children: [
          Expanded(
            child: Text(d.deviceName,
                style: const TextStyle(fontSize: 14),
                maxLines: 1,
                overflow: TextOverflow.ellipsis),
          ),
          if (d.current) ...[
            const SizedBox(width: 8),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
              decoration: BoxDecoration(
                color: context.panel.primary.withValues(alpha: 0.14),
                borderRadius: BorderRadius.circular(999),
              ),
              child: Text('当前',
                  style: TextStyle(fontSize: 11, height: 1.3, color: context.panel.primary)),
            ),
          ],
        ],
      ),
      subtitle: Text('最近活跃 ${_fuzzyLastSeen(d.lastSeenAt)}',
          style: TextStyle(fontSize: 12, color: context.panel.textMuted)),
      trailing: d.current
          ? null // 当前设备不可吊销(吊销等于把自己踢下线)
          : TextButton(
              onPressed: () => _revoke(d),
              style: TextButton.styleFrom(
                foregroundColor: context.panel.error,
                textStyle: const TextStyle(fontSize: 13),
              ),
              child: const Text('移除'),
            ),
    );
  }
}

/// 相对时间:刚刚 / x 分钟前 / x 小时前 / x 天前,更早回退「MM-dd HH:mm」。
String _fuzzyLastSeen(String rfc3339) {
  final t = DateTime.tryParse(rfc3339)?.toLocal();
  if (t == null || t.isAfter(DateTime.now())) return rfc3339.isEmpty ? '--' : rfc3339;
  final diff = DateTime.now().difference(t);
  if (diff.inMinutes < 1) return '刚刚';
  if (diff.inMinutes < 60) return '${diff.inMinutes} 分钟前';
  if (diff.inHours < 24) return '${diff.inHours} 小时前';
  if (diff.inDays < 7) return '${diff.inDays} 天前';
  return formatTime(rfc3339);
}
