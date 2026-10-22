import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'app.dart';
import 'core/api/api_client.dart';
import 'core/providers.dart';
import 'core/storage/app_store.dart';
import 'router.dart';

/// 同步启动:先 runApp 渲染引导页,存储初始化与会话校验在 BootPage 异步完成,
/// 避免任何插件/网络异常阻塞首帧(白屏)。
/// 全局异常经 runZonedGuarded/FlutterError.onError 打印到 logcat(release 可见)。
void main() {
  runZonedGuarded(() {
    WidgetsFlutterBinding.ensureInitialized();
    // ignore: avoid_print
    FlutterError.onError = (d) => print('[LitePanel] FlutterError: ${d.exception}');

    final store = AppStore();
    final router = createRouter(initialLocation: '/boot');

    // 任意请求返回 401 → 仅吊销活跃 token(服务器条目与地址保留),回登录页预填该服务器
    ApiClient.onUnauthorized = () {
      unawaited(store.invalidateActiveToken());
      router.go('/login');
    };

    runApp(
      ProviderScope(
        overrides: [appStoreProvider.overrideWithValue(store)],
        child: LitePanelApp(router: router),
      ),
    );
    // ignore: avoid_print
  }, (e, s) => print('[LitePanel] 未捕获异常: $e\n$s'));
}
