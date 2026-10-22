import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:litepanel_app/core/settings/app_settings.dart';

void main() {
  group('toJson/fromJson roundtrip', () {
    test('各 ThemeMode 均可往返', () {
      for (final mode in ThemeMode.values) {
        final s = AppSettings(themeMode: mode);
        final s2 = AppSettings.fromJson(s.toJson());
        expect(s2.themeMode, mode, reason: 'themeMode=$mode 往返失真');
      }
    });

    test('全字段往返', () {
      const s = AppSettings(
        themeMode: ThemeMode.light,
        primaryColor: Color(0xFF06B6D4),
        bgPath: '/tmp/app_bg.png',
        bgOpacity: 0.6,
      );
      final s2 = AppSettings.fromJson(s.toJson());
      expect(s2.themeMode, ThemeMode.light);
      expect(s2.primaryColor, const Color(0xFF06B6D4));
      expect(s2.bgPath, '/tmp/app_bg.png');
      expect(s2.bgOpacity, 0.6);
    });

    test('可空字段为 null 时序列化省略且解析回 null', () {
      const s = AppSettings();
      final json = s.toJson();
      expect(json.containsKey('primary_color'), isFalse);
      expect(json.containsKey('bg_path'), isFalse);
      final s2 = AppSettings.fromJson(json);
      expect(s2.primaryColor, isNull);
      expect(s2.bgPath, isNull);
    });
  });

  group('脏数据容错', () {
    test('theme_mode 越界回退 dark', () {
      expect(AppSettings.fromJson({'theme_mode': 99}).themeMode,
          ThemeMode.dark);
      expect(AppSettings.fromJson({'theme_mode': -1}).themeMode,
          ThemeMode.dark);
    });

    test('theme_mode 类型不符回退 dark', () {
      expect(AppSettings.fromJson({'theme_mode': 'dark'}).themeMode,
          ThemeMode.dark);
    });

    test('primary_color 非法回退 null', () {
      expect(AppSettings.fromJson({'primary_color': 'nope'}).primaryColor,
          isNull);
    });

    test('bg_path 空串回退 null', () {
      expect(AppSettings.fromJson({'bg_path': ''}).bgPath, isNull);
      expect(AppSettings.fromJson({'bg_path': 42}).bgPath, isNull);
    });

    test('bg_opacity 缺省 0.35', () {
      expect(AppSettings.fromJson({}).bgOpacity, 0.35);
      expect(AppSettings.fromJson({'bg_opacity': 'x'}).bgOpacity, 0.35);
    });

    test('bg_opacity 越界/非法回退 0.35(json 层兜底)', () {
      expect(AppSettings.fromJson({'bg_opacity': 1.5}).bgOpacity, 0.35);
      expect(AppSettings.fromJson({'bg_opacity': -0.1}).bgOpacity, 0.35);
    });

    test('整体为 null 回全默认', () {
      final s = AppSettings.fromJson(null);
      expect(s.themeMode, ThemeMode.dark);
      expect(s.primaryColor, isNull);
      expect(s.bgPath, isNull);
      expect(s.bgOpacity, 0.35);
    });
  });

  group('copyWith 哨兵', () {
    test('显式传 null 可把 primaryColor/bgPath 置空', () {
      const s = AppSettings(
        primaryColor: Color(0xFF3D7FFF),
        bgPath: '/tmp/app_bg.jpg',
        bgOpacity: 0.5,
      );
      final s2 = s.copyWith(primaryColor: null, bgPath: null);
      expect(s2.primaryColor, isNull);
      expect(s2.bgPath, isNull);
      // 其余字段不受影响
      expect(s2.bgOpacity, 0.5);
      expect(s2.themeMode, ThemeMode.dark);
    });

    test('不传的 nullable 字段保持原值', () {
      const s = AppSettings(
        primaryColor: Color(0xFF06B6D4),
        bgPath: '/tmp/app_bg.webp',
      );
      final s2 = s.copyWith(themeMode: ThemeMode.system, bgOpacity: 0.8);
      expect(s2.primaryColor, const Color(0xFF06B6D4));
      expect(s2.bgPath, '/tmp/app_bg.webp');
      expect(s2.themeMode, ThemeMode.system);
      expect(s2.bgOpacity, 0.8);
    });

    test('普通字段仍可用新值覆盖', () {
      const s = AppSettings(primaryColor: Color(0xFF06B6D4));
      final s2 = s.copyWith(primaryColor: const Color(0xFFE5484D));
      expect(s2.primaryColor, const Color(0xFFE5484D));
    });
  });

  group('bgOpacity 越界', () {
    test('构造不 clamp(原值透传)', () {
      const s = AppSettings(bgOpacity: 5);
      expect(s.bgOpacity, 5);
      expect(s.copyWith(bgOpacity: -1).bgOpacity, -1);
    });

    test('越界值经 json 层(fromJson)兜底回 0.35', () {
      const s = AppSettings(bgOpacity: 5);
      final s2 = AppSettings.fromJson(s.toJson());
      expect(s2.bgOpacity, 0.35);
    });
  });
}
