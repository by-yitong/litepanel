import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/api/api_client.dart';
import '../../core/providers.dart';
import '../../core/theme/theme.dart';

/// 启动引导页:runApp 先渲染本页,异步完成存储初始化与会话校验,
/// 之后跳 /home 或 /login。任何初始化异常都降级到登录页,不再阻塞启动。
class BootPage extends ConsumerStatefulWidget {
  const BootPage({super.key});

  @override
  ConsumerState<BootPage> createState() => _BootPageState();
}

class _BootPageState extends ConsumerState<BootPage> {
  @override
  void initState() {
    super.initState();
    _boot();
  }

  Future<void> _boot() async {
    final store = ref.read(appStoreProvider);
    var target = '/login';
    try {
      await store.init();
      if (store.token != null && (store.serverUrl?.isNotEmpty ?? false)) {
        try {
          final me =
              await ApiClient(store).get<Map<String, dynamic>>('/auth/me');
          await store.setUsername(me['username'] as String?);
          await store.setRole(me['role'] as String?);
          await store.setAvatar((me['avatar'] as String?) ?? '');
          target = '/home';
        } catch (e) {
          // ignore: avoid_print
          print('[LitePanel] 会话校验失败,清除凭据: $e');
          await store.clear();
        }
      }
    } catch (e) {
      // 存储插件异常:降级进登录页(内存态仍可登录),原因打印到 logcat
      // ignore: avoid_print
      print('[LitePanel] 启动初始化异常,降级登录页: $e');
    }
    if (!mounted) return;
    context.go(target);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 72,
              height: 72,
              decoration: BoxDecoration(
                color: context.panel.primary,
                borderRadius: BorderRadius.circular(20),
              ),
              child: const Icon(Icons.dns_outlined, color: Colors.white, size: 36),
            ),
            const SizedBox(height: 16),
            Text('LitePanel',
                style: TextStyle(
                    fontSize: 24,
                    fontWeight: FontWeight.w700,
                    color: context.panel.textPrimary)),
            const SizedBox(height: 24),
            const SizedBox(
              width: 22,
              height: 22,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
          ],
        ),
      ),
    );
  }
}
