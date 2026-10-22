import 'package:flutter_riverpod/flutter_riverpod.dart';
// Riverpod 3 起 StateProvider 移入 legacy,本项目沿用其可变 state 写法。
import 'package:flutter_riverpod/legacy.dart';

import 'api/api_client.dart';
import 'settings/app_settings.dart';
import 'storage/app_store.dart';

/// main 启动时 overrideWithValue 注入已完成 init 的实例。
final appStoreProvider = Provider<AppStore>((ref) {
  throw UnimplementedError('appStoreProvider must be overridden in main');
});

final apiClientProvider = Provider<ApiClient>((ref) {
  return ApiClient(ref.watch(appStoreProvider));
});

/// 当前用户(username/role/avatar),登录/登出后经页面重建读取新值;
/// 抽屉内写回 store 后调用方需 invalidate 本 provider 触发刷新。
final meProvider = Provider<({String? username, String? role, String avatar})>((ref) {
  final store = ref.watch(appStoreProvider);
  return (username: store.username, role: store.role, avatar: store.avatar);
});

/// 是否 admin。
final isAdminProvider = Provider<bool>((ref) => ref.watch(meProvider).role == 'admin');

/// 首页应用 id 列表(编辑页保存后原地更新)。
final homeAppsProvider = StateProvider<List<String>>((ref) => ref.watch(appStoreProvider).homeApps);

/// 底部导航 id 列表(编辑页保存后原地更新)。
final bottomTabsProvider =
    StateProvider<List<String>>((ref) => ref.watch(appStoreProvider).bottomTabs);

/// 应用外观设置(主题模式/主色/背景图):写侧须同时调用 store.setSettings 持久化,
/// 本 provider 只管会话内即时生效。
final appSettingsProvider =
    StateProvider<AppSettings>((ref) => ref.watch(appStoreProvider).settings);
