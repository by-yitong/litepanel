import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/providers.dart';
import 'package:litepanel_app/core/storage/app_store.dart';
import 'package:litepanel_app/core/widgets/panel_avatar.dart';

/// 测试用 AppStore:不调 init()(不触平台通道),字段直接注入内存。
AppStore makeStore({
  String? serverUrl,
  String? token,
  String avatar = '',
  String username = 'Admin',
}) {
  final store = AppStore();
  store.serverUrl = serverUrl;
  store.token = token;
  store.avatar = avatar;
  store.username = username;
  return store;
}

void main() {
  Future<void> pump(WidgetTester tester, Widget child, AppStore store) {
    return tester.pumpWidget(
      ProviderScope(
        overrides: [appStoreProvider.overrideWithValue(store)],
        child: MaterialApp(home: Scaffold(body: Center(child: child))),
      ),
    );
  }

  testWidgets('预设键渲染对应底色与图标,不渲染首字母', (tester) async {
    final preset = kAvatarPresets.first; // a01
    await pump(tester, PanelAvatar(preset.key, 'Admin', 40), makeStore());

    expect(find.byIcon(preset.icon), findsOneWidget);
    expect(find.text('A'), findsNothing);
  });

  testWidgets('空键/未知键回退首字母样式', (tester) async {
    await pump(tester, PanelAvatar('', 'Admin', 40), makeStore());
    expect(find.text('A'), findsOneWidget);

    await pump(tester, PanelAvatar('a99', 'Admin', 40), makeStore());
    expect(find.text('A'), findsOneWidget);
  });

  testWidgets('自定义路径渲染带鉴权头的圆形网络图', (tester) async {
    await pump(
      tester,
      PanelAvatar('/api/v1/avatars/u1.png', 'Admin', 48),
      makeStore(serverUrl: 'http://192.168.1.10:8899', token: 'tok-1'),
    );

    expect(find.byType(Image), findsOneWidget);
    expect(find.byType(ClipOval), findsOneWidget);
    expect(find.text('A'), findsNothing);
  });

  testWidgets('自定义路径网络图加载失败:不 crash,回退首字母渲染', (tester) async {
    // flutter_test 环境无真实网络(HTTP 请求直接失败),走 errorBuilder 分支
    await pump(
      tester,
      PanelAvatar('/api/v1/avatars/u1.png', 'Admin', 48),
      makeStore(serverUrl: 'http://192.168.1.10:8899', token: 'tok-1'),
    );
    expect(find.byType(Image), findsOneWidget);

    await tester.pump(const Duration(seconds: 1)); // 等网络失败触发 errorBuilder
    await tester.pump(const Duration(seconds: 1));
    expect(tester.takeException(), isNull);
    expect(find.text('A'), findsOneWidget);
  });

  testWidgets('自定义路径但 serverUrl 为空:直接回退首字母', (tester) async {
    await pump(
      tester,
      PanelAvatar('/api/v1/avatars/u1.png', 'Admin', 48),
      makeStore(),
    );

    expect(find.byType(Image), findsNothing);
    expect(find.text('A'), findsOneWidget);
  });

  group('sniffImageMime', () {
    test('PNG 魔数 → image/png', () {
      final bytes = Uint8List.fromList(
          [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3]);
      expect(sniffImageMime(bytes), 'image/png');
    });

    test('JPEG 魔数 → image/jpeg', () {
      final bytes =
          Uint8List.fromList([0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 9, 9]);
      expect(sniffImageMime(bytes), 'image/jpeg');
    });

    test('非法字节(GIF 头/空数据)→ null', () {
      expect(
        sniffImageMime(Uint8List.fromList([0x47, 0x49, 0x46, 0x38])),
        isNull,
      );
      expect(sniffImageMime(Uint8List(0)), isNull);
    });
  });
}
