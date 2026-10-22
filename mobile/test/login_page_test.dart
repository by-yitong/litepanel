import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/providers.dart';
import 'package:litepanel_app/core/storage/app_store.dart';
import 'package:litepanel_app/core/storage/panel_server.dart';
import 'package:litepanel_app/features/auth/login_page.dart';

/// 测试用 AppStore:覆写 token 读取,绕开 secure_storage 平台通道
/// (widget 测试里未 mock 的通道调用永不返回,会让 _refreshTokens 卡住)。
class _FakeAppStore extends AppStore {
  _FakeAppStore(this._tokenIds);

  final Set<String> _tokenIds;

  @override
  Future<bool> hasServerToken(String serverId) async => _tokenIds.contains(serverId);

  @override
  Future<String?> readServerToken(String serverId) async =>
      _tokenIds.contains(serverId) ? 'fake-token' : null;
}

/// 绑定页(/login):App 只保留扫码绑定,不再有账号密码表单。
void main() {
  const server = PanelServer(
    id: 'abc123',
    name: 'Home NAS',
    url: 'http://192.168.1.10:8899',
    username: 'admin',
    addedAt: '2026-10-20T00:00:00.000',
  );

  AppStore storeWith(List<PanelServer> servers, {Set<String> tokenIds = const {}}) {
    final store = _FakeAppStore(tokenIds); // 不调 init():不触插件,servers 直接注入内存
    store.servers = servers;
    return store;
  }

  Future<void> pumpPage(WidgetTester tester, AppStore store) {
    return tester.pumpWidget(
      ProviderScope(
        overrides: [appStoreProvider.overrideWithValue(store)],
        child: const MaterialApp(home: LoginPage()),
      ),
    );
  }

  testWidgets('绑定页不再提供账号密码登录:无输入框,无用户名/密码字段', (tester) async {
    await pumpPage(tester, storeWith([server]));
    await tester.pumpAndSettle();

    expect(find.byType(TextField), findsNothing);
    expect(find.byType(TextFormField), findsNothing);
    expect(find.text('用户名'), findsNothing);
    expect(find.text('密码'), findsNothing);
    expect(find.byType(Form), findsNothing);
  });

  testWidgets('空态:说明文案 + 放大的「扫码接入」主按钮 + 管理服务器入口', (tester) async {
    await pumpPage(tester, storeWith(const []));
    await tester.pumpAndSettle();

    expect(find.text('扫码接入'), findsOneWidget);
    expect(find.byType(FilledButton), findsOneWidget);
    expect(find.textContaining('设置 → App 接入'), findsOneWidget);
    expect(find.textContaining('扫码绑定'), findsOneWidget);
    expect(find.text('管理服务器'), findsOneWidget);
  });

  testWidgets('已绑定服务器无 token:需重新登录徽标 + 重新绑定按钮,不显示正常', (tester) async {
    await pumpPage(tester, storeWith([server]));
    await tester.pumpAndSettle();

    expect(find.text('已绑定服务器'), findsOneWidget);
    expect(find.text('Home NAS'), findsOneWidget);
    expect(find.text('http://192.168.1.10:8899'), findsOneWidget);
    expect(find.text('需重新登录'), findsOneWidget);
    expect(find.text('重新绑定'), findsOneWidget);
    expect(find.text('正常'), findsNothing);
  });

  testWidgets('已绑定服务器有 token:正常徽标,无重新绑定按钮', (tester) async {
    await pumpPage(tester, storeWith([server], tokenIds: {server.id}));
    await tester.pumpAndSettle();

    expect(find.text('Home NAS'), findsOneWidget);
    expect(find.text('正常'), findsOneWidget);
    expect(find.text('需重新登录'), findsNothing);
    expect(find.text('重新绑定'), findsNothing);
  });
}
